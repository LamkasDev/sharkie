package pkg

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"strings"
)

const (
	pfsBlockSize = 0x10000

	pfsModeSigned    = 0x1
	pfsModeIs64Bit   = 0x2
	pfsModeEncrypted = 0x4

	pfsInodeModeDir = 0x4000
)

type pfsHeader struct {
	Mode        uint16
	DinodeCount uint64
	Seed        []byte
}

type pfsInode struct {
	Mode           uint16
	Size           int64
	Blocks         int64
	DirectBlocks   [12]int64
	IndirectBlocks [5]int64
}

func (i *pfsInode) isDir() bool { return i.Mode&pfsInodeModeDir != 0 }

type pfsDirent struct {
	Inode uint32
	Type  int32
	Name  string
}

// pfsImage reads a PFS filesystem from an underlying ReaderAt. It is safe for
// concurrent use: every read decrypts into its own buffer.
type pfsImage struct {
	r      io.ReaderAt
	header pfsHeader
	inodes []pfsInode
	xts    *xtsCipher
}

func openPfs(r io.ReaderAt, ekpfs []byte) (*pfsImage, error) {
	raw := make([]byte, 0x400)
	if _, err := r.ReadAt(raw, 0); err != nil {
		return nil, fmt.Errorf("read PFS header: %w", err)
	}
	p := &pfsImage{r: r}
	p.header = pfsHeader{
		Mode:        binary.LittleEndian.Uint16(raw[0x1C:]),
		DinodeCount: binary.LittleEndian.Uint64(raw[0x30:]),
		Seed:        raw[0x370:0x380],
	}
	if p.header.Mode&pfsModeEncrypted != 0 {
		if ekpfs == nil {
			return nil, fmt.Errorf("PFS is encrypted but no EKPFS was provided")
		}
		var err error
		if p.xts, err = derivePfsXtsKey(ekpfs, p.header.Seed); err != nil {
			return nil, err
		}
	}
	if p.header.DinodeCount == 0 || p.header.DinodeCount > 1<<24 {
		return nil, fmt.Errorf("implausible PFS inode count %d", p.header.DinodeCount)
	}
	if err := p.readInodes(); err != nil {
		return nil, err
	}

	return p, nil
}

// readBlock reads and decrypts one 0x10000-byte block into buf.
func (p *pfsImage) readBlock(block int64, buf []byte) error {
	n, err := p.r.ReadAt(buf[:pfsBlockSize], block*pfsBlockSize)
	if err != nil && !(err == io.EOF && n > 0) {
		return fmt.Errorf("read PFS block %d: %w", block, err)
	}
	clear(buf[n:pfsBlockSize])
	if p.xts != nil {
		for s := range int64(pfsBlockSize / xtsSectorSize) {
			sector := block*(pfsBlockSize/xtsSectorSize) + s
			if sector >= 16 { // The header block is never encrypted.
				p.xts.decryptSector(buf[s*xtsSectorSize:(s+1)*xtsSectorSize], uint64(sector))
			}
		}
	}

	return nil
}

func (p *pfsImage) readInodes() error {
	is64 := p.header.Mode&pfsModeIs64Bit != 0
	signed := p.header.Mode&pfsModeSigned != 0
	inodeSize := int64(0xA8)
	if is64 {
		inodeSize = 0x310
	} else if signed {
		inodeSize = 0x2C8
	}
	ptrSize, slot, firstPtr := int64(4), int64(4), int64(100)
	if is64 {
		ptrSize, slot, firstPtr = 8, 8, 104
	}
	if signed {
		slot += 32
	}
	readPtr := func(b []byte, off int64) int64 {
		if signed {
			off += 32
		}
		if ptrSize == 8 {
			return int64(binary.LittleEndian.Uint64(b[off:]))
		}
		return int64(int32(binary.LittleEndian.Uint32(b[off:])))
	}

	p.inodes = make([]pfsInode, p.header.DinodeCount)
	buf := make([]byte, pfsBlockSize)
	pos, loaded := int64(pfsBlockSize), int64(-1) // Inode table starts at block 1.
	for i := range p.inodes {
		block := pos / pfsBlockSize
		if block != loaded {
			if err := p.readBlock(block, buf); err != nil {
				return err
			}
			loaded = block
		}
		b := buf[pos%pfsBlockSize : pos%pfsBlockSize+inodeSize]
		ino := &p.inodes[i]
		ino.Mode = binary.LittleEndian.Uint16(b[0:])
		ino.Size = int64(binary.LittleEndian.Uint64(b[8:]))
		if is64 {
			ino.Blocks = int64(binary.LittleEndian.Uint64(b[96:]))
		} else {
			ino.Blocks = int64(binary.LittleEndian.Uint32(b[96:]))
		}
		for j := range ino.DirectBlocks {
			ino.DirectBlocks[j] = readPtr(b, firstPtr+int64(j)*slot)
		}
		for j := range ino.IndirectBlocks {
			ino.IndirectBlocks[j] = readPtr(b, firstPtr+int64(12+j)*slot)
		}
		pos += inodeSize
		// An inode never straddles a block boundary.
		if pos%pfsBlockSize > pfsBlockSize-inodeSize {
			pos += pfsBlockSize - pos%pfsBlockSize
		}
	}

	return nil
}

func (p *pfsImage) inode(n uint32) *pfsInode {
	if int(n) >= len(p.inodes) {
		return nil
	}

	return &p.inodes[n]
}

// urootInode is 2, or 3 when inode 2 is a collision_resolver file.
func (p *pfsImage) urootInode() uint32 {
	if ino := p.inode(2); ino != nil && ino.isDir() {
		return 2
	}

	return 3
}

// fileBlocks lists the data block numbers of an inode in file order.
// A pointer of -1 marks a contiguous run continuing from the previous block.
func (p *pfsImage) fileBlocks(ino *pfsInode) ([]int64, error) {
	blocks := make([]int64, 0, ino.Blocks)
	last := int64(-1)
	for _, block := range ino.DirectBlocks {
		if block == -1 {
			if last <= 0 {
				break
			}
			for int64(len(blocks)) < ino.Blocks {
				last++
				blocks = append(blocks, last)
			}
			return blocks, nil
		}
		if block <= 0 {
			break
		}
		last = block
		blocks = append(blocks, block)
	}
	buf := make([]byte, pfsBlockSize)
	for level, ib := range ino.IndirectBlocks {
		if ib <= 0 || int64(len(blocks)) >= ino.Blocks {
			break
		}
		var err error
		if blocks, err = p.collectIndirect(ib, level+1, blocks, &last, ino.Blocks, buf); err != nil {
			return nil, err
		}
	}

	return blocks, nil
}

func (p *pfsImage) collectIndirect(block int64, depth int, blocks []int64, last *int64, total int64, buf []byte) ([]int64, error) {
	if err := p.readBlock(block, buf); err != nil {
		return nil, err
	}
	// Copy pointers out: recursion reuses buf.
	signed := p.header.Mode&pfsModeSigned != 0
	is64 := p.header.Mode&pfsModeIs64Bit != 0
	ptrSize, entry := 4, 4
	if is64 {
		ptrSize, entry = 8, 8
	}
	if signed {
		entry += 32
	}
	ptrs := make([]int64, 0, pfsBlockSize/entry)
	for off := 0; off+entry <= pfsBlockSize; off += entry {
		at := off
		if signed {
			at += 32
		}
		if ptrSize == 8 {
			ptrs = append(ptrs, int64(binary.LittleEndian.Uint64(buf[at:])))
		} else {
			ptrs = append(ptrs, int64(int32(binary.LittleEndian.Uint32(buf[at:]))))
		}
	}
	for _, ptr := range ptrs {
		if int64(len(blocks)) >= total {
			break
		}
		if ptr == -1 {
			if *last <= 0 {
				continue
			}
			for int64(len(blocks)) < total {
				*last++
				blocks = append(blocks, *last)
			}
			break
		}
		if ptr <= 0 {
			continue
		}
		if depth == 1 {
			*last = ptr
			blocks = append(blocks, ptr)
			continue
		}
		var err error
		if blocks, err = p.collectIndirect(ptr, depth-1, blocks, last, total, buf); err != nil {
			return nil, err
		}
	}

	return blocks, nil
}

// readDirents returns the entries of a directory inode. Entries may straddle
// block boundaries, so the directory is parsed as one contiguous stream.
func (p *pfsImage) readDirents(dir *pfsInode) ([]pfsDirent, error) {
	blocks, err := p.fileBlocks(dir)
	if err != nil {
		return nil, err
	}
	data := make([]byte, len(blocks)*pfsBlockSize)
	for i, block := range blocks {
		if err = p.readBlock(block, data[i*pfsBlockSize:]); err != nil {
			return nil, err
		}
	}
	var result []pfsDirent
	for off := 0; off+16 <= len(data); {
		ino := binary.LittleEndian.Uint32(data[off:])
		typ := int32(binary.LittleEndian.Uint32(data[off+4:]))
		nameLen := int(int32(binary.LittleEndian.Uint32(data[off+8:])))
		entSize := int(int32(binary.LittleEndian.Uint32(data[off+12:])))
		if nameLen < 0 || nameLen > 0x400 || entSize < 16+nameLen || entSize > 0x400 || off+16+nameLen > len(data) {
			// Padding: either the end of the directory or the zeroed tail of a
			// block whose writer does not straddle entries. Skip to the next block.
			next := (off/pfsBlockSize + 1) * pfsBlockSize
			if next >= len(data) {
				break
			}
			off = next
			continue
		}
		name := string(bytes.TrimRight(data[off+16:off+16+nameLen], "\x00"))
		result = append(result, pfsDirent{Inode: ino, Type: typ, Name: name})
		off += entSize
	}

	return result, nil
}

// fileReader returns a ReaderAt over an inode's (decrypted) contents.
func (p *pfsImage) fileReader(ino *pfsInode) (*pfsFileReader, error) {
	blocks, err := p.fileBlocks(ino)
	if err != nil {
		return nil, err
	}

	return &pfsFileReader{pfs: p, blocks: blocks, size: ino.Size}, nil
}

// findFile resolves a top-level name, via the flat path table first (real
// FPKGs may leave the uroot dirents empty), then the uroot directory.
func (p *pfsImage) findFile(name string) (*pfsInode, error) {
	if fpt := p.inode(1); fpt != nil && fpt.Size > 0 {
		var want uint32
		for _, c := range "/" + name {
			want = uint32(strings.ToUpper(string(c))[0]) + 31*want
		}
		r, err := p.fileReader(fpt)
		if err != nil {
			return nil, err
		}
		data := make([]byte, fpt.Size)
		if _, err = r.ReadAt(data, 0); err != nil && err != io.EOF {
			return nil, err
		}
		for i := 0; i+8 <= len(data); i += 8 {
			hash := binary.LittleEndian.Uint32(data[i:])
			ino := binary.LittleEndian.Uint32(data[i+4:]) & 0x0FFFFFFF
			if hash == want && int(ino) < len(p.inodes) {
				return &p.inodes[ino], nil
			}
		}
	}
	root := p.inode(p.urootInode())
	if root == nil {
		return nil, fmt.Errorf("PFS has no root directory")
	}
	dirents, err := p.readDirents(root)
	if err != nil {
		return nil, err
	}
	for _, d := range dirents {
		if strings.EqualFold(d.Name, name) && int(d.Inode) < len(p.inodes) {
			return &p.inodes[d.Inode], nil
		}
	}

	return nil, fmt.Errorf("%s not found in PFS", name)
}

type pfsFileReader struct {
	pfs    *pfsImage
	blocks []int64
	size   int64
}

func (f *pfsFileReader) Size() int64 { return f.size }

func (f *pfsFileReader) ReadAt(dst []byte, off int64) (int, error) {
	if off >= f.size {
		return 0, io.EOF
	}
	var buf []byte
	total := 0
	for len(dst) > 0 && off < f.size {
		index := off / pfsBlockSize
		if index >= int64(len(f.blocks)) {
			return total, fmt.Errorf("PFS file block %d beyond allocation", index)
		}
		inBlock := off % pfsBlockSize
		n := min(int64(len(dst)), pfsBlockSize-inBlock, f.size-off)
		if inBlock == 0 && n == pfsBlockSize {
			// Whole block: decrypt straight into the destination.
			if err := f.pfs.readBlock(f.blocks[index], dst[:pfsBlockSize]); err != nil {
				return total, err
			}
		} else {
			if buf == nil {
				buf = make([]byte, pfsBlockSize)
			}
			if err := f.pfs.readBlock(f.blocks[index], buf); err != nil {
				return total, err
			}
			copy(dst, buf[inBlock:inBlock+n])
		}
		dst = dst[n:]
		off += n
		total += int(n)
	}
	if len(dst) > 0 {
		return total, io.EOF
	}

	return total, nil
}

// pfscReader decompresses a PFSC image (pfs_image.dat) on demand.
type pfscReader struct {
	r         io.ReaderAt
	blockSize int64
	size      int64
	offsets   []int64
}

const pfscMagic = 0x43534650 // "PFSC"

func openPfsc(r io.ReaderAt) (*pfscReader, bool, error) {
	hdr := make([]byte, 0x30)
	if _, err := r.ReadAt(hdr, 0); err != nil {
		return nil, false, fmt.Errorf("read PFSC header: %w", err)
	}
	if binary.LittleEndian.Uint32(hdr[0:]) != pfscMagic {
		return nil, false, nil
	}
	c := &pfscReader{
		r:         r,
		blockSize: int64(binary.LittleEndian.Uint32(hdr[0x0C:])),
		size:      int64(binary.LittleEndian.Uint64(hdr[0x28:])),
	}
	if c.blockSize <= 0 || c.blockSize > 1<<24 {
		return nil, true, fmt.Errorf("implausible PFSC block size 0x%X", c.blockSize)
	}
	count := (c.size + c.blockSize - 1) / c.blockSize
	table := make([]byte, (count+1)*8)
	if _, err := r.ReadAt(table, int64(binary.LittleEndian.Uint64(hdr[0x18:]))); err != nil {
		return nil, true, fmt.Errorf("read PFSC block table: %w", err)
	}
	c.offsets = make([]int64, count+1)
	for i := range c.offsets {
		c.offsets[i] = int64(binary.LittleEndian.Uint64(table[i*8:]))
	}

	return c, true, nil
}

func (c *pfscReader) readBlock(index int64, out []byte) (int, error) {
	start, end := c.offsets[index], c.offsets[index+1]
	expected := min(c.blockSize, c.size-index*c.blockSize)
	compressed := make([]byte, end-start)
	if _, err := c.r.ReadAt(compressed, start); err != nil && err != io.EOF {
		return 0, fmt.Errorf("read PFSC block %d: %w", index, err)
	}
	if int64(len(compressed)) == c.blockSize {
		return copy(out[:expected], compressed), nil // Stored raw.
	}
	var dec io.ReadCloser
	var err error
	if len(compressed) >= 2 && compressed[0]&0x0F == 0x08 {
		dec, err = zlib.NewReader(bytes.NewReader(compressed))
		if err != nil {
			return 0, fmt.Errorf("PFSC block %d: %w", index, err)
		}
	} else {
		dec = flate.NewReader(bytes.NewReader(compressed))
	}
	defer dec.Close()
	n, err := io.ReadFull(dec, out[:expected])
	if err != nil && err != io.ErrUnexpectedEOF {
		return n, fmt.Errorf("decompress PFSC block %d: %w", index, err)
	}

	return n, nil
}

func (c *pfscReader) ReadAt(dst []byte, off int64) (int, error) {
	if off >= c.size {
		return 0, io.EOF
	}
	var buf []byte
	total := 0
	for len(dst) > 0 && off < c.size {
		index := off / c.blockSize
		inBlock := off % c.blockSize
		if buf == nil {
			buf = make([]byte, c.blockSize)
		}
		n, err := c.readBlock(index, buf)
		if err != nil {
			return total, err
		}
		take := min(int64(len(dst)), int64(n)-inBlock)
		if take <= 0 {
			break
		}
		copy(dst, buf[inBlock:inBlock+take])
		dst = dst[take:]
		off += take
		total += int(take)
	}
	if len(dst) > 0 {
		return total, io.EOF
	}

	return total, nil
}
