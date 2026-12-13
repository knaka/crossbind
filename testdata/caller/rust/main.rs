// The caller that the test of crossbind links with the C export of the fixture of a callee, such as testdata/callee/go/fixture, to call each of its functions through the binding of Rust.

#[path = "fixture_gen.rs"]
mod fixture_gen;

use fixture_gen::*;

fn main() {
    let c = new_counter("abc", 2);
    assert_eq!(c.name(), "abc");
    assert_eq!(c.total(), 2);
    assert_eq!(c.ratio(), 0.5);
    assert_eq!(c.raw(), b"abc");
    assert!(c.flag());
    assert_eq!(c.add(3).unwrap(), 5);
    assert_eq!(c.add(-1).unwrap_err().0, "negative");
    assert_eq!(c.describe(), ("abc=5".to_string(), 1));

    let mut seen = Vec::new();
    c.each(2, |i, label, data, even| {
        seen.push((i, label.to_string(), data.to_vec(), even))
    });
    assert_eq!(
        seen,
        [
            (0, "abc".to_string(), b"abc".to_vec(), true),
            (1, "abc".to_string(), b"abc".to_vec(), false)
        ]
    );

    let copy = c.copy();
    assert_eq!(c.add(1).unwrap(), 6);
    assert_eq!(copy.total(), 5);
    let merged = merge(&c, &copy);
    assert_eq!(merged.name(), "abc+abc");
    assert_eq!(merged.total(), 11);

    assert_eq!(reverse(b"abc"), b"cba");
    assert_eq!(reverse(b""), b"");
    // A NUL goes through, as strings go with their lengths.
    assert_eq!(upper("h\u{e9}llo\0x"), "H\u{c9}LLO\0X");
    assert_eq!(upper(""), "");
    // Bytes that are not UTF-8 are replaced.
    assert_eq!(invalid(), "a\u{fffd}b");
    assert_eq!(panics().unwrap_err().0, "panic: boom");
    println!("ok");
}
