use corpus_rust::add;

#[test]
fn adds_negatives() {
    assert_eq!(add(-1, -2), -3);
}

#[test]
fn intentionally_fails_integration() {
    assert_eq!(add(1, 1), 99);
}
