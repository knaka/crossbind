// Package fixture is what the tests of crossbind bind: something of each kind that it binds, and some that it skips.
package fixture

import (
	"errors"
	"fmt"
	"strings"
)

// Counter counts.
type Counter struct {
	// Name names the counter.
	Name  string
	Total int
	Ratio float64
	Raw   []byte
	Flag  bool
	// Skipped: a handle as a field, and a map.
	Peer *Counter
	Tags map[string]string
	n    int
}

// NewCounter returns a counter named name that starts at start.
func NewCounter(name string, start int) *Counter {
	return &Counter{Name: name, Total: start, Ratio: 0.5, Raw: []byte(name), Flag: true}
}

// Add adds n, and fails for a negative n.
func (c *Counter) Add(n int) (int, error) {
	if n < 0 {
		return 0, errors.New("negative")
	}
	c.Total += n
	c.n++
	return c.Total, nil
}

// Describe returns the name and the total, and the number of additions.
func (c Counter) Describe() (string, int32) {
	return fmt.Sprintf("%s=%d", c.Name, c.Total), int32(c.n)
}

// Each calls cb times times, with the index, the name, its bytes, and whether the index is even.
func (c *Counter) Each(times uint8, cb func(i int, label string, data []byte, even bool)) {
	for i := range int(times) {
		cb(i, c.Name, c.Raw, i%2 == 0)
	}
}

// Copy returns a copy of the counter, which a handle of its own holds.
func (c *Counter) Copy() Counter {
	return *c
}

// Merge returns a new counter with the totals of a and b.
func Merge(a *Counter, b Counter) *Counter {
	return NewCounter(a.Name+"+"+b.Name, a.Total+b.Total)
}

// Reverse returns data reversed.
func Reverse(data []byte) []byte {
	out := make([]byte, len(data))
	for i, b := range data {
		out[len(data)-1-i] = b
	}
	return out
}

// Upper returns s in upper case.
func Upper(s string) string {
	return strings.ToUpper(s)
}

// Invalid returns a string that is not UTF-8.
func Invalid() string {
	return "a\xffb"
}

// Panics panics.
func Panics() error {
	panic("boom")
}

// Skipped.

type Kind int

func KindOf() Kind { return 0 }

func Sum(ns ...int) int { return len(ns) }

func Keys(m map[string]int) []string { return nil }

func Identity[T any](x T) T { return x }
