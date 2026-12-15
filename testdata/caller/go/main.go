// The caller that the test of crossbind links with the C export of the fixture of a callee, such as testdata/callee/rust/fixture, to call each of its functions through the binding of Go.
package main

import (
	"fmt"
	"os"
	"reflect"
	"strings"

	"caller/fixture"
)

// check exits with the two values, if they differ.
func check(what string, got, want any) {
	if !reflect.DeepEqual(got, want) {
		fmt.Printf("%s: got %#v, want %#v\n", what, got, want)
		os.Exit(1)
	}
}

// must returns value, or exits with err.
func must[T any](value T, err error) T {
	check("error", err, nil)
	return value
}

// panicOf is the panic of f, or nil if it returns.
func panicOf(f func()) (value any) {
	defer (func() { value = recover() })()
	f()
	return nil
}

// growStack uses more stack than a goroutine starts with, so that the runtime copies the stack, and checks the pointers on it.
func growStack(depth int) int {
	var pad [1024]byte
	pad[depth%len(pad)] = 1
	if depth == 0 {
		return 0
	}
	return growStack(depth-1) + int(pad[depth%len(pad)])
}

// call is the arguments of a call of the callback of Each.
type call struct {
	i     int64
	label string
	data  []byte
	even  bool
}

func main() {
	c := must(fixture.NewCounter("abc", 2))
	defer (func() { c.Close() })()
	check("Name", c.Name(), "abc")
	check("Total", c.Total(), int64(2))
	check("Ratio", c.Ratio(), 0.5)
	check("Raw", c.Raw(), []byte("abc"))
	check("Flag", c.Flag(), true)
	check("Add", must(c.Add(3)), int64(5))
	_, err := c.Add(-1)
	check("Add of a negative", fmt.Sprint(err), "negative")
	label, n, err := c.Describe()
	check("Describe", []any{label, n, err}, []any{"abc=5", int32(1), nil})

	var seen []call
	check("Each", c.Each(2, func(i int64, label string, data []byte, even bool) {
		seen = append(seen, call{i, label, data, even})
	}), nil)
	check("the calls of Each", seen, []call{{0, "abc", []byte("abc"), true}, {1, "abc", []byte("abc"), false}})

	duplicate := must(c.Copy())
	check("Add", must(c.Add(1)), int64(6))
	check("Total of the copy", duplicate.Total(), int64(5))
	merged := must(fixture.Merge(c, duplicate))
	check("Name of Merge", merged.Name(), "abc+abc")
	check("Total of Merge", merged.Total(), int64(11))
	merged.Close()

	check("Reverse", must(fixture.Reverse([]byte("abc"))), []byte("cba"))
	check("Reverse of none", must(fixture.Reverse(nil)), []byte{})
	// A NUL goes through, as strings go with their lengths.
	check("Upper", must(fixture.Upper("héllo\x00x")), "HÉLLO\x00X")
	check("Upper of none", must(fixture.Upper("")), "")
	check("Invalid", must(fixture.Invalid()), "a�b")
	check("Panics", fmt.Sprint(fixture.Panics()), "panic: boom")
	_, err = fixture.Upper("a\xffb")
	check("a string that is not UTF-8", fmt.Sprint(err), "the argument s is not UTF-8")

	// An empty string and no bytes, whose pointers may be no addresses, on a stack that moves during the callback.
	empty := must(fixture.NewCounter("", 0))
	check("Each of an empty name", empty.Each(1, func(_ int64, label string, data []byte, _ bool) {
		check("growStack", growStack(1000), 1000)
		check("the empty name", label, "")
		check("no bytes", data, []byte{})
	}), nil)
	empty.Close()

	// The callbacks of one call, each with its own closure.
	var names []string
	var shared int64
	check("Visit", fixture.Visit(3, func(i uint64, name string) { names = append(names, fmt.Sprintf("%d=%s", i, name)) }, func(i int64) { shared += i }), nil)
	check("the calls of Visit", []any{strings.Join(names, ","), shared}, []any{"0=0,1=1,2=2", int64(3)})

	// A panic of a callback comes out of the call, and the callback is not called again, nor the counter left in use.
	calls := 0
	check("a panic of a callback", panicOf(func() {
		c.Each(3, func(int64, string, []byte, bool) {
			calls++
			panic("stop")
		})
	}), "stop")
	check("the calls of a callback that panics", calls, 1)
	check("Add after a panic", must(c.Add(1)), int64(7))

	// A value that a call uses is neither changed nor released by its callback.
	check("Each", c.Each(1, func(int64, string, []byte, bool) {
		_, err := c.Add(1)
		check("Add in a callback", fmt.Sprint(err), "the Counter is in use")
		check("Total in a callback", c.Total(), int64(7))
	}), nil)
	check("Close in a callback", panicOf(func() {
		c.Each(1, func(int64, string, []byte, bool) { c.Close() })
	}), "fixture: a callback closes a handle that the call uses")

	duplicate.Close()
	duplicate.Close()
	check("a closed handle", panicOf(func() { duplicate.Total() }), "fixture: use of a closed handle")
	(*fixture.Counter)(nil).Close()
	fmt.Println("ok")
}
