//! What the tests of crossbind bind as a callee of Rust: something of each kind that it binds, and some that it skips. It offers the API of testdata/callee/go/fixture, which the callers call.

use std::collections::HashMap;

/// Counter counts.
#[derive(Clone)]
pub struct Counter {
    /// Name names the counter.
    pub name: String,
    pub total: i64,
    pub ratio: f64,
    pub raw: Vec<u8>,
    pub flag: bool,
    /// Skipped: a handle as a field.
    pub peer: Option<Box<Counter>>,
    /// Skipped: a map.
    pub tags: HashMap<String, String>,
    n: i32,
}

impl Counter {
    /// Add adds n, and fails for a negative n.
    pub fn add(&mut self, n: i64) -> Result<i64, String> {
        if n < 0 {
            return Err("negative".to_owned());
        }
        self.total += n;
        self.n += 1;
        Ok(self.total)
    }

    /// Describe returns the name and the total, and the number of additions.
    pub fn describe(&self) -> (String, i32) {
        (format!("{}={}", self.name, self.total), self.n)
    }

    /// Each calls cb times times, with the index, the name, its bytes, and whether the index is even.
    pub fn each(&self, times: u8, mut cb: impl FnMut(i64, &str, &[u8], bool)) {
        for i in 0..i64::from(times) {
            cb(i, &self.name, &self.raw, i % 2 == 0);
        }
    }

    /// Copy returns a copy of the counter, which a handle of its own holds.
    pub fn copy(&self) -> Counter {
        self.clone()
    }

    /// Skipped: it takes the counter.
    pub fn into_name(self) -> String {
        self.name
    }
}

/// NewCounter returns a counter named name that starts at start.
pub fn new_counter(name: &str, start: i64) -> Counter {
    Counter {
        name: name.to_owned(),
        total: start,
        ratio: 0.5,
        raw: name.as_bytes().to_vec(),
        flag: true,
        peer: None,
        tags: HashMap::new(),
        n: 0,
    }
}

/// Merge returns a new counter with the totals of a and b.
pub fn merge(a: &Counter, b: &Counter) -> Counter {
    new_counter(&format!("{}+{}", a.name, b.name), a.total + b.total)
}

/// Reverse returns data reversed.
pub fn reverse(data: &[u8]) -> Vec<u8> {
    data.iter().rev().copied().collect()
}

/// Upper returns s in upper case.
pub fn upper(s: &str) -> String {
    s.to_uppercase()
}

/// Invalid returns what a string that is not UTF-8 becomes, as a string of Rust cannot be one.
pub fn invalid() -> String {
    "a\u{fffd}b".to_owned()
}

/// Panics panics.
pub fn panics() -> Result<(), String> {
    panic!("boom")
}

// What Go does not have, which the callers do not call, but which the C export is to be built of.

/// Widen returns n and m, whose types are as wide as the platform makes them.
pub fn widen(n: usize, m: isize) -> (usize, isize) {
    (n, m)
}

/// Keep takes s and data for its own.
pub fn keep(s: String, data: Vec<u8>) -> u64 {
    (s.len() + data.len()) as u64
}

/// Rename names the counter c.
pub fn rename(c: &mut Counter, name: &str) {
    c.name = name.to_owned();
}

/// Visit calls cb n times with a count and its name, and shared with each count.
pub fn visit(n: usize, cb: &mut dyn FnMut(usize, &str), shared: &dyn Fn(isize)) {
    for i in 0..n {
        cb(i, &i.to_string());
        shared(i as isize);
    }
}

// Skipped.

pub enum Kind {
    Zero,
}

pub fn kind_of() -> Kind {
    Kind::Zero
}

pub fn keys(m: &HashMap<String, i64>) -> Vec<String> {
    m.keys().cloned().collect()
}

pub fn identity<T>(x: T) -> T {
    x
}
