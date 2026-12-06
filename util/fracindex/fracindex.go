// Package fracindex places items in an order with fractional indexes: positions
// that leave room between any two of them, so that an item is inserted or moved by
// giving it a new position, without changing any other.
//
// The positions are the ones of David Greenspan's fractional indexing, see
// https://observablehq.com/@dgreensp/implementing-fractional-indexing. A position
// is a string of the digits 0-9, A-Z and a-z, whose order is also the order of
// their bytes, so that positions compared byte by byte sort as the numbers they
// stand for. It has two parts:
//
//   - an integer part, whose first character, a letter, gives its length, that
//     character included: 2 for a, 3 for b, up to 27 for z, and 2 for Z, 3 for Y,
//     up to 27 for A. The lowercase letters start the integers from a0 upward, the
//     uppercase ones those below it: Zy, Zz, a0, a1, ..., az, b00, b01.
//   - a fractional part: the rest of the string, possibly empty, not ending with 0.
//
// The smallest integer part, A followed by 26 0, is not a position on its own, so
// that there is always a position before another, after another, and between two
// different ones.
//
// Positions are specified in positions.md of https://github.com/git-bug/spec.
package fracindex

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
)

// digits are the digits of a position, in increasing order, which is also the
// order of their bytes.
const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// smallestInteger is the smallest integer part, A followed by 26 0, which is not a
// position on its own.
const smallestInteger = "A00000000000000000000000000"

// Validate checks a position: an integer part of the length its first letter
// gives, then a fractional part not ending with 0, all of the digits 0-9, A-Z and
// a-z.
func Validate(position string) error {
	if position == "" {
		return fmt.Errorf("empty position")
	}
	for i := 0; i < len(position); i++ {
		if strings.IndexByte(digits, position[i]) < 0 {
			return fmt.Errorf("position %q has a character other than 0-9, A-Z and a-z", position)
		}
	}
	length, ok := integerLength(position[0])
	if !ok {
		return fmt.Errorf("position %q doesn't start with a letter", position)
	}
	if len(position) < length {
		return fmt.Errorf("position %q is shorter than its integer part of %d characters", position, length)
	}
	if position == smallestInteger {
		return fmt.Errorf("position %q is the smallest integer part alone", position)
	}
	if len(position) > length && position[len(position)-1] == '0' {
		return fmt.Errorf("position %q has a fractional part ending with 0", position)
	}
	return nil
}

// Between returns a position p with low < p < high, picked at random among
// them, as positions.md §4 asks of a list that several people edit at the same
// time: two of them inserting at the same place rarely pick the same position. An
// empty low stands for the start of the list, an empty high for its end.
func Between(low, high string) (string, error) {
	positions, err := BetweenN(low, high, 1)
	if err != nil {
		return "", err
	}
	return positions[0], nil
}

// BetweenN returns n positions in increasing order, between low and high as
// Between returns one. They are close to each other, around a single point picked
// at random: the positions that someone else picks at the same place, at the same
// time, then fall before or after them, not among them. It panics if n is
// negative.
func BetweenN(low, high string, n int) ([]string, error) {
	if n < 0 {
		panic("fracindex: negative number of positions")
	}
	for _, position := range []string{low, high} {
		if position == "" {
			continue
		}
		if err := Validate(position); err != nil {
			return nil, err
		}
	}
	if low != "" && high != "" && low >= high {
		return nil, fmt.Errorf("no position between %q and %q", low, high)
	}

	// halve the gap randomDepth times, keeping a half picked at random: one of
	// 2^randomDepth places
	for range randomDepth {
		middle := midpoint(low, high)
		if rand.IntN(2) == 0 {
			low = middle
		} else {
			high = middle
		}
	}
	return spread(low, high, n), nil
}

// randomDepth is how many times BetweenN halves the gap. Two writers inserting at
// the same place then pick the same point one time in 256, which costs positions
// about a character and a half.
const randomDepth = 8

// spread returns n positions in increasing order between low and high: their
// midpoint, and the others on either side of it.
func spread(low, high string, n int) []string {
	if n == 0 {
		return nil
	}
	middle := midpoint(low, high)
	return slices.Concat(
		spread(low, middle, (n-1)/2),
		[]string{middle},
		spread(middle, high, n-1-(n-1)/2),
	)
}

// midpoint returns the position that Greenspan's implementation gives between low
// and high, valid positions with low < high, either empty for an end of the list.
// It keeps positions short: at an end, the integer part next to the other bound,
// so that positions added one after another go a0, a1, a2; in between, an integer
// part between the two if there is one, otherwise the middle of their fractional
// parts.
func midpoint(low, high string) string {
	switch {
	case low == "" && high == "":
		return "a0"

	case low == "":
		// the integer part of high alone if it has a fractional part, otherwise
		// the integer below it
		integer, fraction := split(high)
		switch {
		case integer == smallestInteger:
			return integer + mid("", fraction)
		case fraction != "":
			return integer
		}
		lower := decrement(integer)
		if lower == smallestInteger {
			return lower + mid("", "")
		}
		return lower

	case high == "":
		// the integer above the one of low, if there is one
		integer, fraction := split(low)
		if higher, ok := increment(integer); ok {
			return higher
		}
		return integer + mid(fraction, "")

	default:
		integerLow, fractionLow := split(low)
		integerHigh, fractionHigh := split(high)
		if integerLow == integerHigh {
			return integerLow + mid(fractionLow, fractionHigh)
		}
		// the integer above the one of low, if it is still below high
		if higher, ok := increment(integerLow); ok && higher < high {
			return higher
		}
		return integerLow + mid(fractionLow, "")
	}
}

// integerLength returns the length of an integer part starting with head, false
// if head is not a letter.
func integerLength(head byte) (int, bool) {
	switch {
	case 'a' <= head && head <= 'z':
		return int(head-'a') + 2, true
	case 'A' <= head && head <= 'Z':
		return int('Z'-head) + 2, true
	default:
		return 0, false
	}
}

// split returns the integer and the fractional part of a valid position.
func split(position string) (integer, fraction string) {
	length, _ := integerLength(position[0])
	return position[:length], position[length:]
}

// increment returns the integer part following integer, false if integer is the
// largest one.
func increment(integer string) (string, bool) {
	head, body := integer[0], []byte(integer[1:])
	for i := len(body) - 1; i >= 0; i-- {
		d := strings.IndexByte(digits, body[i])
		if d < len(digits)-1 {
			body[i] = digits[d+1]
			return string(head) + string(body), true
		}
		body[i] = digits[0]
	}

	// every digit carried, and is now 0: the next integer is one digit longer
	// with a lowercase head, one digit shorter with an uppercase one
	switch head {
	case 'Z':
		return "a0", true
	case 'z':
		return "", false
	}
	head++
	if head > 'a' {
		body = append(body, digits[0])
	} else {
		body = body[1:]
	}
	return string(head) + string(body), true
}

// decrement returns the integer part preceding integer, which must be above the
// smallest one.
func decrement(integer string) string {
	head, body := integer[0], []byte(integer[1:])
	for i := len(body) - 1; i >= 0; i-- {
		d := strings.IndexByte(digits, body[i])
		if d > 0 {
			body[i] = digits[d-1]
			return string(head) + string(body)
		}
		body[i] = digits[len(digits)-1]
	}

	// every digit borrowed, and is now z: the previous integer is one digit
	// shorter with a lowercase head, one digit longer with an uppercase one
	if head == 'a' {
		return "Zz"
	}
	head--
	if head < 'Z' {
		body = append(body, digits[len(digits)-1])
	} else {
		body = body[1:]
	}
	return string(head) + string(body)
}

// mid returns a fractional part between the fractional parts before and after,
// before sorting before after. An empty before stands for the smallest fractional
// part, an empty after for the end of them.
func mid(before, after string) string {
	// digit returns the digit of before at index i, which past its end is 0
	digit := func(i int) int {
		if i < len(before) {
			return strings.IndexByte(digits, before[i])
		}
		return 0
	}

	// keep the digits that before and after share
	if after != "" {
		n := 0
		for n < len(after) && digits[digit(n)] == after[n] {
			n++
		}
		if n > 0 {
			return after[:n] + mid(before[min(n, len(before)):], after[n:])
		}
	}

	// the first digits differ: take one in between if there is one
	low := digit(0)
	high := len(digits)
	if after != "" {
		high = strings.IndexByte(digits, after[0])
	}
	if high-low > 1 {
		return digits[(low+high+1)/2 : (low+high+1)/2+1]
	}

	// they follow each other: the first digit of after alone is in between if after
	// has more, otherwise keep the first digit of before and go one digit further
	if len(after) > 1 {
		return after[:1]
	}
	return digits[low:low+1] + mid(before[min(1, len(before)):], "")
}
