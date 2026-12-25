// Package secret implements Telegram's secret chats: end-to-end encryption
// between two devices, which the server can't read. It knows nothing about the
// network. The rules are at https://core.telegram.org/api/end-to-end.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"math/big"

	"github.com/gotd/ige"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/crypto"
)

const (
	keySize = 256
	// Padding makes the length of a message harder to guess.
	minPadding, maxPadding = 12, 1024
)

// errDrop is for messages which nobody with the key wrote. All reasons look
// the same, as the rules ask for.
var errDrop = errors.New("this message can't be decrypted")

// Params are the numbers for the exchange of keys, from the server.
type Params struct {
	G int
	P []byte
}

// Check makes sure that the server didn't choose numbers which make keys weak.
func (p Params) Check() error { return crypto.CheckDH(p.G, new(big.Int).SetBytes(p.P)) }

func (p Params) inRange(public []byte) error {
	x := new(big.Int).SetBytes(public)
	return crypto.CheckDHParams(new(big.Int).SetBytes(p.P), big.NewInt(int64(p.G)), x, x)
}

// Make returns a new secret number and the public one to send. The extra
// randomness from the server is only ever added to our own.
func (p Params) Make(extra []byte) (own, public []byte, err error) {
	for range 16 {
		own = make([]byte, keySize)
		if _, err := rand.Read(own); err != nil {
			return nil, nil, err
		}
		if len(extra) >= keySize {
			subtle.XORBytes(own, own, extra[:keySize])
		}
		g := new(big.Int).Exp(big.NewInt(int64(p.G)), new(big.Int).SetBytes(own), new(big.Int).SetBytes(p.P))
		public = g.FillBytes(make([]byte, keySize))
		if p.inRange(public) == nil {
			return own, public, nil
		}
	}
	return nil, nil, errors.New("couldn't make a key")
}

// Key is what both sides get from their own number and the other's public one.
func (p Params) Key(own, public []byte) ([]byte, error) {
	if len(own) != keySize {
		return nil, errors.New("there is no number for the key")
	}
	if err := p.inRange(public); err != nil {
		return nil, err
	}
	k := new(big.Int).Exp(new(big.Int).SetBytes(public), new(big.Int).SetBytes(own), new(big.Int).SetBytes(p.P))
	return k.FillBytes(make([]byte, keySize)), nil
}

// Fingerprint tells keys apart. It isn't for people to compare.
func Fingerprint(key []byte) int64 {
	sum := sha1.Sum(key)
	return int64(binary.LittleEndian.Uint64(sum[12:]))
}

// Picture is what people compare to be sure that nobody is in the middle: 144
// colors of two bits each.
func Picture(key []byte) []byte {
	a, b := sha1.Sum(key), sha256.Sum256(key)
	return append(a[:16:16], b[:20]...)
}

func side(starter bool) crypto.Side {
	if starter {
		return crypto.Client
	}
	return crypto.Server
}

// seal encrypts a message. starter says whether its sender began the chat.
func seal(key []byte, starter bool, data []byte) ([]byte, error) {
	buf := binary.LittleEndian.AppendUint32(nil, uint32(len(data)))
	buf = append(buf, data...)
	var more [1]byte
	if _, err := rand.Read(more[:]); err != nil {
		return nil, err
	}
	n := minPadding + (16-(len(buf)+minPadding)%16)%16 + int(more[0]&15)*16
	padding := make([]byte, n)
	if _, err := rand.Read(padding); err != nil {
		return nil, err
	}
	buf = append(buf, padding...)

	k := crypto.Key(key)
	msgKey := crypto.MessageKey(k, buf, side(starter))
	aesKey, iv := crypto.Keys(k, msgKey, side(starter))
	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return nil, err
	}
	out := binary.LittleEndian.AppendUint64(nil, uint64(Fingerprint(key)))
	out = append(out, msgKey[:]...)
	body := make([]byte, len(buf))
	ige.EncryptBlocks(block, iv[:], body, buf)
	return append(out, body...), nil
}

// unseal decrypts what the other side sealed. old allows the first version of
// the protocol, which some apps may use until they know that we have the second.
func unseal(key []byte, starter bool, raw []byte, old bool) (data []byte, usedOld bool, err error) {
	if len(raw) < 24+16 || (len(raw)-24)%16 != 0 || int64(binary.LittleEndian.Uint64(raw)) != Fingerprint(key) {
		return nil, false, errDrop
	}
	k, msgKey, body := crypto.Key(key), bin.Int128(raw[8:24]), raw[24:]
	aesKey, iv := crypto.Keys(k, msgKey, side(starter))
	plain := make([]byte, len(body))
	ige.DecryptAES256Blocks(aesKey[:], iv[:], plain, body)
	want := crypto.MessageKey(k, plain, side(starter))
	n := int64(binary.LittleEndian.Uint32(plain))
	padding := int64(len(plain)) - 4 - n
	if subtle.ConstantTimeCompare(want[:], msgKey[:]) == 1 {
		if n%4 != 0 || padding < minPadding || padding > maxPadding {
			return nil, false, errDrop
		}
		return plain[4 : 4+n], false, nil
	}
	if !old {
		return nil, false, errDrop
	}

	aesKey, iv = crypto.OldKeys(k, msgKey, crypto.Client)
	ige.DecryptAES256Blocks(aesKey[:], iv[:], plain, body)
	n = int64(binary.LittleEndian.Uint32(plain))
	padding = int64(len(plain)) - 4 - n
	if n%4 != 0 || padding < 0 || padding > 15 {
		return nil, false, errDrop
	}
	sum := sha1.Sum(plain[:4+n])
	if subtle.ConstantTimeCompare(sum[4:], msgKey[:]) != 1 {
		return nil, false, errDrop
	}
	return plain[4 : 4+n], true, nil
}

// Files have a key of their own, which is in the message.

// FileKey makes one.
func FileKey() (key, iv []byte, err error) {
	b := make([]byte, 64)
	if _, err := rand.Read(b); err != nil {
		return nil, nil, err
	}
	return b[:32:32], b[32:], nil
}

// FilePrint is how the server calls the key of a file.
func FilePrint(key, iv []byte) int {
	sum := md5.Sum(append(append([]byte(nil), key...), iv...))
	return int(int32(binary.LittleEndian.Uint32(sum[:]) ^ binary.LittleEndian.Uint32(sum[4:])))
}

// SealedSize is the size of an encrypted file.
func SealedSize(n int64) int64 { return (n + 15) / 16 * 16 }

// chain keeps the state between the pieces of a file, which the library doesn't:
// the last block encrypted, then as plain text.
func chain(iv, sealed, plain []byte) {
	copy(iv[:16], sealed[len(sealed)-16:])
	copy(iv[16:], plain[len(plain)-16:])
}

type sealer struct {
	from  io.Reader
	block cipher.Block
	iv    []byte
	out   []byte // encrypted, but not read yet
	buf   []byte
	done  bool
}

// SealFile encrypts while reading.
func SealFile(r io.Reader, key, iv []byte) (io.Reader, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(key) != 32 || len(iv) != 32 {
		return nil, errors.New("this isn't the key of a file")
	}
	return &sealer{from: r, block: block, iv: append([]byte(nil), iv...), buf: make([]byte, 64<<10)}, nil
}

func (s *sealer) Read(p []byte) (int, error) {
	for len(s.out) == 0 {
		if s.done {
			return 0, io.EOF
		}
		n, err := io.ReadFull(s.from, s.buf)
		switch {
		case err == io.EOF || err == io.ErrUnexpectedEOF:
			s.done = true
		case err != nil:
			return 0, err
		}
		full := (n + 15) / 16 * 16
		if _, err := rand.Read(s.buf[n:full]); err != nil {
			return 0, err
		}
		if full == 0 {
			continue
		}
		s.out = make([]byte, full)
		ige.EncryptBlocks(s.block, s.iv, s.out, s.buf[:full])
		chain(s.iv, s.out, s.buf[:full])
	}
	n := copy(p, s.out)
	s.out = s.out[n:]
	return n, nil
}

// Unsealer decrypts a file which is written to it in order.
type Unsealer struct {
	to    io.Writer
	block cipher.Block
	iv    []byte
	left  int64 // without the padding
	rest  []byte
}

// UnsealFile writes the decrypted file to w. size is its real size.
func UnsealFile(w io.Writer, key, iv []byte, size int64) (*Unsealer, error) {
	if len(key) != 32 || len(iv) != 32 || size < 0 {
		return nil, errors.New("this isn't the key of a file")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return &Unsealer{to: w, block: block, iv: append([]byte(nil), iv...), left: size}, nil
}

func (u *Unsealer) Write(p []byte) (int, error) {
	u.rest = append(u.rest, p...)
	n := len(u.rest) / 16 * 16
	if n == 0 {
		return len(p), nil
	}
	plain := make([]byte, n)
	ige.DecryptBlocks(u.block, u.iv, plain, u.rest[:n])
	chain(u.iv, u.rest[:n], plain)
	u.rest = append([]byte(nil), u.rest[n:]...)
	plain = plain[:min(int64(n), u.left)]
	u.left -= int64(len(plain))
	if _, err := u.to.Write(plain); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close reports whether all of the file was there.
func (u *Unsealer) Close() error {
	if u.left != 0 || len(u.rest) != 0 {
		return errors.New("the file isn't complete")
	}
	return nil
}
