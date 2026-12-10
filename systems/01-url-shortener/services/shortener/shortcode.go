// Package shortener holds the code shared by the API and the worker.
package shortener

import "math/bits"

const (
	alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	// Length of a generated code.
	Length = 7
	// Space is 62^7.
	Space uint64 = 62 * 62 * 62 * 62 * 62 * 62 * 62
	// Multiplier is odd and not a multiple of 31, so it is coprime with 62^7 and the mapping is one-to-one.
	Multiplier uint64 = 2_176_477_521_929
	offset     uint64 = 916_132_831
)

// Encode turns a database sequence number into a 7-character code (see ADR 0002).
func Encode(sequence uint64) string {
	// The product does not fit in 64 bits, so it is kept as a high and a low word.
	hi, lo := bits.Mul64(sequence%Space, Multiplier)
	lo, carry := bits.Add64(lo, offset, 0)
	value := bits.Rem64(hi+carry, lo, Space)
	var code [Length]byte
	for i := Length - 1; i >= 0; i-- {
		code[i] = alphabet[value%62]
		value /= 62
	}
	return string(code[:])
}
