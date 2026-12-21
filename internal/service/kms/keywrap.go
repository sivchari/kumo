package kms

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// AES Key Wrap with Padding (RFC 5649), the AES half of the RSA_AES_KEY_WRAP
// wrapping algorithms.

const (
	// kwBlockSize is the size of a semiblock in the RFC 3394 wrapping rounds.
	kwBlockSize = 8
	// kwRounds is the number of wrapping passes over the data.
	kwRounds = 6
)

// kwpIVPrefix is the fixed high half of the RFC 5649 alternative initial value;
// the low half carries the unpadded plaintext length.
var kwpIVPrefix = [4]byte{0xA6, 0x59, 0x59, 0xA6}

// errKeyUnwrap reports a wrapped key that fails the RFC 5649 integrity check.
var errKeyUnwrap = errors.New("kms: key unwrap failed")

// aesKeyWrapPad wraps plaintext under kek per RFC 5649. The plaintext must not
// be empty.
func aesKeyWrapPad(kek, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, fmt.Errorf("new AES cipher: %w", err)
	}

	if len(plaintext) == 0 || len(plaintext) > math.MaxUint32 {
		return nil, errKeyUnwrap
	}

	paddedLen := (len(plaintext) + kwBlockSize - 1) / kwBlockSize * kwBlockSize
	buf := make([]byte, kwBlockSize+paddedLen)
	copy(buf, kwpIVPrefix[:])
	binary.BigEndian.PutUint32(buf[4:kwBlockSize], uint32(len(plaintext)&math.MaxUint32))
	copy(buf[kwBlockSize:], plaintext)

	if paddedLen == kwBlockSize {
		block.Encrypt(buf, buf)

		return buf, nil
	}

	kwWrap(block, buf)

	return buf, nil
}

// aesKeyUnwrapPad reverses aesKeyWrapPad, failing when the integrity check
// does not hold.
func aesKeyUnwrapPad(kek, wrapped []byte) ([]byte, error) {
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, fmt.Errorf("new AES cipher: %w", err)
	}

	if len(wrapped) < 2*kwBlockSize || len(wrapped)%kwBlockSize != 0 {
		return nil, errKeyUnwrap
	}

	buf := make([]byte, len(wrapped))

	if len(wrapped) == 2*kwBlockSize {
		block.Decrypt(buf, wrapped)
	} else {
		copy(buf, wrapped)
		kwUnwrap(block, buf)
	}

	payload := buf[kwBlockSize:]
	length := int(binary.BigEndian.Uint32(buf[4:kwBlockSize]))

	if !bytes.Equal(buf[:4], kwpIVPrefix[:]) || length > len(payload) || length <= len(payload)-kwBlockSize {
		return nil, errKeyUnwrap
	}

	for _, b := range payload[length:] {
		if b != 0 {
			return nil, errKeyUnwrap
		}
	}

	return payload[:length], nil
}

// roundCounter is the RFC 3394 step counter t = n*j + i for round j and
// semiblock i of n.
func roundCounter(n, j, i int) uint64 {
	return uint64(max(n*j+i, 0))
}

// kwWrap runs the RFC 3394 wrapping rounds over buf, which holds the initial
// value followed by the semiblocks to wrap.
func kwWrap(block cipher.Block, buf []byte) {
	n := len(buf)/kwBlockSize - 1

	var b [2 * kwBlockSize]byte

	for j := range kwRounds {
		for i := 1; i <= n; i++ {
			copy(b[:kwBlockSize], buf[:kwBlockSize])
			copy(b[kwBlockSize:], buf[i*kwBlockSize:(i+1)*kwBlockSize])
			block.Encrypt(b[:], b[:])

			binary.BigEndian.PutUint64(b[:kwBlockSize], binary.BigEndian.Uint64(b[:kwBlockSize])^roundCounter(n, j, i))

			copy(buf[:kwBlockSize], b[:kwBlockSize])
			copy(buf[i*kwBlockSize:(i+1)*kwBlockSize], b[kwBlockSize:])
		}
	}
}

// kwUnwrap runs the RFC 3394 unwrapping rounds over buf in place.
func kwUnwrap(block cipher.Block, buf []byte) {
	n := len(buf)/kwBlockSize - 1

	var b [2 * kwBlockSize]byte

	for j := kwRounds - 1; j >= 0; j-- {
		for i := n; i >= 1; i-- {
			binary.BigEndian.PutUint64(b[:kwBlockSize], binary.BigEndian.Uint64(buf[:kwBlockSize])^roundCounter(n, j, i))
			copy(b[kwBlockSize:], buf[i*kwBlockSize:(i+1)*kwBlockSize])
			block.Decrypt(b[:], b[:])

			copy(buf[:kwBlockSize], b[:kwBlockSize])
			copy(buf[i*kwBlockSize:(i+1)*kwBlockSize], b[kwBlockSize:])
		}
	}
}
