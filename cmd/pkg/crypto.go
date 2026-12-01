package pkg

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// DefaultPasscode is the all-zero passcode used by virtually every fake PKG.
const DefaultPasscode = "00000000000000000000000000000000"

// deriveKey derives dk_index from the content ID and passcode:
// SHA256( SHA256(BE32(index)) || SHA256(contentId padded to 48) || passcode ).
func deriveKey(contentId string, passcode string, index uint32) [32]byte {
	var indexBytes [4]byte
	binary.BigEndian.PutUint32(indexBytes[:], index)
	indexHash := sha256.Sum256(indexBytes[:])
	var cid [48]byte
	copy(cid[:], contentId)
	cidHash := sha256.Sum256(cid[:])

	data := make([]byte, 0, 96)
	data = append(data, indexHash[:]...)
	data = append(data, cidHash[:]...)
	data = append(data, passcode...)
	return sha256.Sum256(data)
}

// deriveEntryKey returns the AES-128-CBC (iv, key) for an encrypted entry:
// SHA256(raw 32-byte entry record || dk)[0:16] / [16:32].
func deriveEntryKey(entry *Entry, dk []byte) (iv []byte, key []byte) {
	material := make([]byte, 0, 64)
	material = append(material, entry.Raw[:]...)
	material = append(material, dk...)
	hash := sha256.Sum256(material)
	return hash[:16], hash[16:32]
}

// decryptAesCbc decrypts data (zero-padded to a 16-byte multiple) and truncates to size.
func decryptAesCbc(key, iv, data []byte, size int) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	padded := make([]byte, (len(data)+15)&^15)
	copy(padded, data)
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(padded, padded)
	if size > len(padded) {
		size = len(padded)
	}

	return padded[:size], nil
}

// entryKeyDigestMatches checks ENTRY_KEYS digest[i] == SHA256(dk) XOR dk.
func entryKeyDigestMatches(entryKeys []byte, index int, dk []byte) bool {
	expected := entryKeys[32+index*32 : 32+index*32+32]
	actual := sha256.Sum256(dk)
	for i := range actual {
		if actual[i]^dk[i] != expected[i] {
			return false
		}
	}

	return true
}

func rsaDecrypt(key *rsa.PrivateKey, data []byte) ([]byte, error) {
	return rsa.DecryptPKCS1v15(rand.Reader, key, data)
}

// derivePfsXtsKey derives the AES-XTS key from EKPFS and the PFS header seed:
// HMAC-SHA256(EKPFS, LE32(1) || seed) = tweakKey[0:16] || dataKey[16:32].
func derivePfsXtsKey(ekpfs []byte, seed []byte) (*xtsCipher, error) {
	mac := hmac.New(sha256.New, ekpfs)
	mac.Write([]byte{1, 0, 0, 0})
	mac.Write(seed)
	encKey := mac.Sum(nil)
	return newXtsCipher(encKey[16:32], encKey[0:16])
}

// xtsCipher is AES-128-XTS with the standard (IEEE P1619) little-endian
// tweak convention and a 0x1000-byte data unit, as used by PS4 PFS images.
type xtsCipher struct {
	data  cipher.Block
	tweak cipher.Block
}

const xtsSectorSize = 0x1000

func newXtsCipher(dataKey, tweakKey []byte) (*xtsCipher, error) {
	data, err := aes.NewCipher(dataKey)
	if err != nil {
		return nil, fmt.Errorf("xts data key: %w", err)
	}
	tweak, err := aes.NewCipher(tweakKey)
	if err != nil {
		return nil, fmt.Errorf("xts tweak key: %w", err)
	}

	return &xtsCipher{data: data, tweak: tweak}, nil
}

// decryptSector decrypts one 0x1000-byte data unit in place.
func (x *xtsCipher) decryptSector(buf []byte, sector uint64) {
	var t [16]byte
	binary.LittleEndian.PutUint64(t[:8], sector)
	x.tweak.Encrypt(t[:], t[:])
	for off := 0; off < xtsSectorSize; off += 16 {
		b := buf[off : off+16]
		for i := range 16 {
			b[i] ^= t[i]
		}
		x.data.Decrypt(b, b)
		for i := range 16 {
			b[i] ^= t[i]
		}
		// Multiply tweak by x in GF(2^128), little-endian convention.
		var carry byte
		for i := range 16 {
			next := t[i] >> 7
			t[i] = t[i]<<1 | carry
			carry = next
		}
		if carry != 0 {
			t[0] ^= 0x87
		}
	}
}
