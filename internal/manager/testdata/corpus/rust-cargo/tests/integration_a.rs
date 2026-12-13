use corpus_rust::{add, double};

#[test]
fn adds_positives() {
    assert_eq!(add(2, 3), 5);
}

#[test]
fn doubles() {
    assert_eq!(double(21), 42);
}
