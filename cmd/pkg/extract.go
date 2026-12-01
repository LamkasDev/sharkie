package pkg

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
)

// Progress reports extraction progress in bytes.
type Progress func(done, total int64, file string)

type extractJob struct {
	ino  *pfsInode
	path string
}

// OpenGameImage opens the inner (Image0) filesystem; outer PFS -> pfs_image.dat -> PFSC -> inner PFS.
func (p *Pkg) openGameImage() (*pfsImage, error) {
	ekpfs, err := p.Ekpfs()
	if err != nil {
		return nil, err
	}
	outerReader, err := p.pfsImageReader()
	if err != nil {
		return nil, err
	}
	outer, err := openPfs(outerReader, ekpfs)
	if err != nil {
		return nil, fmt.Errorf("outer PFS: %w", err)
	}
	imageIno, err := outer.findFile("pfs_image.dat")
	if err != nil {
		return nil, fmt.Errorf("outer PFS: %w", err)
	}
	imageReader, err := outer.fileReader(imageIno)
	if err != nil {
		return nil, err
	}
	var inner io.ReaderAt = imageReader
	pfsc, isPfsc, err := openPfsc(imageReader)
	if err != nil {
		return nil, err
	}
	if isPfsc {
		inner = pfsc
	}
	image, err := openPfs(inner, ekpfs)
	if err != nil {
		return nil, fmt.Errorf("inner PFS: %w", err)
	}

	return image, nil
}

// Extract writes the package to dest in sharkie's layout (dest/Sc0/<system files> and dest/Image0/<game files>).
func (p *Pkg) Extract(dest string, progress Progress) error {
	// Sc0; system entries from the PKG entry table.
	for _, e := range p.Sc0Entries() {
		target, err := safeJoin(dest, filepath.Join("Sc0", filepath.FromSlash(e.Sc0Path())))
		if err != nil {
			return err
		}
		data, err := p.ReadEntry(e)
		if err != nil {
			return fmt.Errorf("Sc0/%s: %w", e.Sc0Path(), err)
		}
		if err = os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		if err = os.WriteFile(target, data, 0644); err != nil {
			return err
		}
	}

	// Image0; the game filesystem.
	image, err := p.openGameImage()
	if err != nil {
		return err
	}
	root := image.inode(image.urootInode())
	if root == nil {
		return fmt.Errorf("inner PFS has no root directory")
	}
	var jobs []extractJob
	var total int64
	if err = image.walk(root, filepath.Join(dest, "Image0"), map[uint32]bool{}, &jobs, &total); err != nil {
		return err
	}

	var done atomic.Int64
	work := make(chan extractJob)
	errs := make(chan error, 1)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			buf := make([]byte, 16*pfsBlockSize)
			for job := range work {
				if err := image.extractFile(job, buf, func(n int64) {
					if progress != nil {
						progress(done.Add(n), total, job.path)
					}
				}); err != nil {
					select {
					case errs <- fmt.Errorf("%s: %w", job.path, err):
					default:
					}
				}
			}
		})
	}
	for _, job := range jobs {
		if len(errs) > 0 {
			break
		}
		work <- job
	}
	close(work)
	wg.Wait()
	select {
	case err = <-errs:
		return err
	default:
	}

	return nil
}

func (p *pfsImage) walk(dir *pfsInode, path string, visited map[uint32]bool, jobs *[]extractJob, total *int64) error {
	if err := os.MkdirAll(path, 0755); err != nil {
		return err
	}
	dirents, err := p.readDirents(dir)
	if err != nil {
		return err
	}
	for _, d := range dirents {
		if d.Name == "." || d.Name == ".." || d.Name == "flat_path_table" {
			continue
		}
		ino := p.inode(d.Inode)
		if ino == nil {
			continue
		}
		// A dirent name must be one plain path component.
		if !filepath.IsLocal(d.Name) || filepath.Base(d.Name) != d.Name || strings.ContainsAny(d.Name, `/\`) {
			return fmt.Errorf("unsafe file name in package: %q", d.Name)
		}
		target := filepath.Join(path, d.Name)
		if ino.isDir() {
			if visited[d.Inode] {
				continue
			}
			visited[d.Inode] = true
			if err = p.walk(ino, target, visited, jobs, total); err != nil {
				return err
			}
			delete(visited, d.Inode)
			continue
		}
		*jobs = append(*jobs, extractJob{ino: ino, path: target})
		*total += ino.Size
	}

	return nil
}

func (p *pfsImage) extractFile(job extractJob, buf []byte, onWrite func(int64)) error {
	r, err := p.fileReader(job.ino)
	if err != nil {
		return err
	}
	out, err := os.Create(job.path)
	if err != nil {
		return err
	}
	defer out.Close()
	for off := int64(0); off < r.Size(); {
		n := min(int64(len(buf)), r.Size()-off)
		if _, err = r.ReadAt(buf[:n], off); err != nil && err != io.EOF {
			return err
		}
		if _, err = out.Write(buf[:n]); err != nil {
			return err
		}
		off += n
		onWrite(n)
	}

	return out.Close()
}

// safeJoin joins a package-supplied relative path under root, rejecting traversal.
func safeJoin(root, rel string) (string, error) {
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("unsafe path in package: %q", rel)
	}

	return filepath.Join(root, rel), nil
}
