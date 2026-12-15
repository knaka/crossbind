// The directory of the static library of the C export, which the binding, generated next to this file, leaves to the caller: the one above, where the test builds it.

package fixture

// #cgo LDFLAGS: -L${SRCDIR}/..
import "C"
