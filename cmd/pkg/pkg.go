// Package pkg reads PS4 PKG files: the entry table (Sc0 system files) and the
// PFS game image (Image0), decrypting fake/retail-keyed packages.
//
// The format handling is a Go port of OrbisPkgTool by pearlxcore (MIT),
// https://github.com/pearlxcore/OrbisPkgTool, the engine behind PS4PKGTool.
package pkg

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	pkgMagic      = 0x7F434E54 // "\x7FCNT"
	pkgHeaderSize = 0x1000
	entrySize     = 32
)

// Well-known entry IDs.
const (
	EntryIdDigests        = 0x0001
	EntryIdEntryKeys      = 0x0010
	EntryIdImageKey       = 0x0020
	EntryIdGeneralDigests = 0x0080
	EntryIdMetas          = 0x0100
	EntryIdEntryNames     = 0x0200
	EntryIdParamSfo       = 0x1000
	EntryIdIcon0Png       = 0x1200
)

// knownEntryNames is the fallback for entries the name table does not cover.
var knownEntryNames = map[uint32]string{
	0x0400: "license.dat",
	0x0401: "license.info",
	0x0402: "nptitle.dat",
	0x0403: "npbind.dat",
	0x0404: "selfinfo.dat",
	0x0406: "imageinfo.dat",
	0x0408: "origin-deltainfo.dat",
	0x0409: "psreserved.dat",
	0x1000: "param.sfo",
	0x1001: "playgo-chunk.dat",
	0x1002: "playgo-chunk.sha",
	0x1003: "playgo-manifest.xml",
	0x1004: "pronunciation.xml",
	0x1005: "pronunciation.sig",
	0x1006: "pic1.png",
	0x1008: "app/playgo-chunk.dat",
	0x100B: "shareparam.json",
	0x100C: "shareoverlayimage.png",
	0x100D: "save_data.png",
	0x1200: "icon0.png",
	0x1220: "pic0.png",
	0x1240: "snd0.at9",
	0x1260: "changeinfo/changeinfo.xml",
	0x1280: "icon0.dds",
	0x12A0: "pic0.dds",
	0x12C0: "pic1.dds",
	0x1400: "trophy/trophy00.trp",
}

// metaEntryIds are package-internal tables, never extracted as files.
var metaEntryIds = map[uint32]bool{
	EntryIdDigests: true, EntryIdEntryKeys: true, EntryIdImageKey: true,
	EntryIdGeneralDigests: true, EntryIdMetas: true, EntryIdEntryNames: true,
}

type Header struct {
	Flags            uint32
	EntryCount       uint32
	EntryTableOffset uint32
	ContentId        string
	ContentType      uint32
	PfsImageOffset   uint64
	PfsImageSize     uint64
}

type Entry struct {
	Id              uint32
	NameTableOffset uint32
	Flags1          uint32
	Flags2          uint32
	DataOffset      uint32
	DataSize        uint32
	Raw             [entrySize]byte
	Name            string
}

// IsEncrypted reports whether the entry data is AES-CBC encrypted.
func (e *Entry) IsEncrypted() bool { return e.Flags1&0x80000000 != 0 }

// KeyIndex selects which derived key decrypts this entry.
func (e *Entry) KeyIndex() int { return int((e.Flags2 & 0xF000) >> 12) }

type Pkg struct {
	file        *os.File
	size        int64
	Header      Header
	Entries     []*Entry
	derivedKeys [7][]byte
	ekpfs       []byte
}

// Open parses a PKG file and recovers its keys with the default passcode.
func Open(path string) (*Pkg, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	p, err := newPkg(file)
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return p, nil
}

func newPkg(file *os.File) (*Pkg, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	p := &Pkg{file: file, size: info.Size()}
	hdr := make([]byte, pkgHeaderSize)
	if _, err = file.ReadAt(hdr, 0); err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	if binary.BigEndian.Uint32(hdr[0:]) != pkgMagic {
		return nil, fmt.Errorf("not a PS4 PKG (bad magic)")
	}
	p.Header = Header{
		Flags:            binary.BigEndian.Uint32(hdr[0x04:]),
		EntryCount:       binary.BigEndian.Uint32(hdr[0x10:]),
		EntryTableOffset: binary.BigEndian.Uint32(hdr[0x18:]),
		ContentId:        string(bytes.TrimRight(hdr[0x40:0x70], "\x00")),
		ContentType:      binary.BigEndian.Uint32(hdr[0x74:]),
		PfsImageOffset:   binary.BigEndian.Uint64(hdr[0x410:]),
		PfsImageSize:     binary.BigEndian.Uint64(hdr[0x418:]),
	}
	if err = p.readEntryTable(); err != nil {
		return nil, err
	}
	for i := range p.derivedKeys {
		dk := deriveKey(p.Header.ContentId, DefaultPasscode, uint32(i))
		p.derivedKeys[i] = dk[:]
	}
	if err = p.validateKeys(); err != nil {
		return nil, err
	}

	return p, nil
}

func (p *Pkg) Close() error {
	return p.file.Close()
}

func (p *Pkg) readEntryTable() error {
	h := p.Header
	if int64(h.EntryTableOffset)+int64(h.EntryCount)*entrySize > p.size {
		return fmt.Errorf("entry table is out of bounds")
	}
	table := make([]byte, int(h.EntryCount)*entrySize)
	if _, err := p.file.ReadAt(table, int64(h.EntryTableOffset)); err != nil {
		return fmt.Errorf("read entry table: %w", err)
	}
	var names *Entry
	for i := range int(h.EntryCount) {
		e := &Entry{}
		copy(e.Raw[:], table[i*entrySize:])
		e.Id = binary.BigEndian.Uint32(e.Raw[0:])
		e.NameTableOffset = binary.BigEndian.Uint32(e.Raw[4:])
		e.Flags1 = binary.BigEndian.Uint32(e.Raw[8:])
		e.Flags2 = binary.BigEndian.Uint32(e.Raw[12:])
		e.DataOffset = binary.BigEndian.Uint32(e.Raw[16:])
		e.DataSize = binary.BigEndian.Uint32(e.Raw[20:])
		p.Entries = append(p.Entries, e)
		if e.Id == EntryIdEntryNames {
			names = e
		}
	}

	// Resolve names from the name table, falling back to known IDs.
	var nameTable []byte
	if names != nil && int64(names.DataOffset)+int64(names.DataSize) <= p.size {
		nameTable = make([]byte, names.DataSize)
		if _, err := p.file.ReadAt(nameTable, int64(names.DataOffset)); err != nil {
			return fmt.Errorf("read name table: %w", err)
		}
	}
	for _, e := range p.Entries {
		if e.NameTableOffset > 0 && int(e.NameTableOffset) < len(nameTable) {
			name := nameTable[e.NameTableOffset:]
			if end := bytes.IndexByte(name, 0); end >= 0 {
				name = name[:end]
			}
			e.Name = string(name)
		}
		if e.Name == "" {
			e.Name = knownEntryNames[e.Id]
		}
	}

	return nil
}

// validateKeys checks the passcode-derived keys against ENTRY_KEYS, falling
// back to RSA-recovering dk3 (official PKGs built with an unknown passcode).
func (p *Pkg) validateKeys() error {
	e := p.FindEntry(EntryIdEntryKeys)
	if e == nil || e.DataSize < 32+7*32 {
		return nil
	}
	data, err := p.readRaw(e, min(int(e.DataSize), 32+7*32+7*256))
	if err != nil {
		return err
	}
	for i := range p.derivedKeys {
		if entryKeyDigestMatches(data, i, p.derivedKeys[i]) {
			return nil
		}
	}
	if len(data) >= 32+7*32+4*256 {
		recovered, err := rsaDecrypt(derivedKey3, data[32+7*32+3*256:32+7*32+4*256])
		if err == nil && len(recovered) == 32 && entryKeyDigestMatches(data, 3, recovered) {
			p.derivedKeys[3] = recovered
			return nil
		}
	}

	return fmt.Errorf("passcode mismatch (custom-keyed PKG?)")
}

// FindEntry returns the entry with the given ID, or nil.
func (p *Pkg) FindEntry(id uint32) *Entry {
	for _, e := range p.Entries {
		if e.Id == id {
			return e
		}
	}

	return nil
}

func (p *Pkg) readRaw(e *Entry, size int) ([]byte, error) {
	if int64(e.DataOffset)+int64(size) > p.size {
		return nil, fmt.Errorf("entry 0x%X data is out of bounds", e.Id)
	}
	data := make([]byte, size)
	if _, err := p.file.ReadAt(data, int64(e.DataOffset)); err != nil {
		return nil, fmt.Errorf("read entry 0x%X: %w", e.Id, err)
	}

	return data, nil
}

// ReadEntry returns the (decrypted) contents of an entry.
func (p *Pkg) ReadEntry(e *Entry) ([]byte, error) {
	if !e.IsEncrypted() {
		return p.readRaw(e, int(e.DataSize))
	}
	// Encrypted entries store the full 16-aligned ciphertext; DataSize is logical.
	data, err := p.readRaw(e, int((e.DataSize+15)&^15))
	if err != nil {
		return nil, err
	}
	iv, key := deriveEntryKey(e, p.derivedKeys[e.KeyIndex()&7%7])
	return decryptAesCbc(key, iv, data, int(e.DataSize))
}

// ReadParamSfo returns the raw param.sfo bytes.
func (p *Pkg) ReadParamSfo() ([]byte, error) {
	e := p.FindEntry(EntryIdParamSfo)
	if e == nil {
		return nil, fmt.Errorf("no param.sfo entry")
	}

	return p.ReadEntry(e)
}

// Sc0Entries returns the extractable system file entries.
func (p *Pkg) Sc0Entries() []*Entry {
	var result []*Entry
	for _, e := range p.Entries {
		if !metaEntryIds[e.Id] {
			result = append(result, e)
		}
	}

	return result
}

// Sc0Path returns the entry's path relative to Sc0/.
func (e *Entry) Sc0Path() string {
	if e.Name == "" {
		return fmt.Sprintf("entry_%04X.bin", e.Id)
	}

	return strings.TrimLeft(e.Name, "/")
}

// Ekpfs recovers the PFS image key from the IMAGE_KEY entry.
func (p *Pkg) Ekpfs() ([]byte, error) {
	if p.ekpfs != nil {
		return p.ekpfs, nil
	}
	e := p.FindEntry(EntryIdImageKey)
	if e == nil {
		return nil, fmt.Errorf("no IMAGE_KEY entry")
	}
	data, err := p.readRaw(e, int(e.DataSize))
	if err != nil {
		return nil, err
	}
	iv, key := deriveEntryKey(e, p.derivedKeys[3])
	decrypted, err := decryptAesCbc(key, iv, data, len(data))
	if err != nil {
		return nil, err
	}
	p.ekpfs, err = rsaDecrypt(fakeKeyset, decrypted)
	if err != nil {
		return nil, fmt.Errorf("decrypt EKPFS (non-fake PKG?): %w", err)
	}

	return p.ekpfs, nil
}

// sectionReader exposes the outer PFS image region of the package.
func (p *Pkg) pfsImageReader() (io.ReaderAt, error) {
	h := p.Header
	if h.PfsImageOffset == 0 || int64(h.PfsImageOffset+h.PfsImageSize) > p.size {
		return nil, fmt.Errorf("PFS image is missing or out of bounds")
	}

	return io.NewSectionReader(p.file, int64(h.PfsImageOffset), int64(h.PfsImageSize)), nil
}
