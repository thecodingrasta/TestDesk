//! Library with unit tests, nested modules, doc tests and a macro-generated group.

/// Adds two numbers.
///
/// ```
/// assert_eq!(corpus_rust::add(2, 3), 5);
/// ```
pub fn add(a: i32, b: i32) -> i32 {
    a + b
}

/// Doubles a number.
///
/// ```
/// assert_eq!(corpus_rust::double(4), 8);
/// ```
pub fn double(n: i32) -> i32 {
    n * 2
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn adds_positives() {
        assert_eq!(add(2, 3), 5);
    }

    #[test]
    fn adds_zero() {
        assert_eq!(add(7, 0), 7);
    }

    #[test]
    #[ignore = "ignored on purpose"]
    fn ignored_on_purpose() {}

    #[test]
    #[should_panic(expected = "boom")]
    fn panics_as_expected() {
        panic!("boom");
    }

    #[test]
    fn intentionally_fails_1() {
        assert_eq!(add(1, 1), 99);
    }

    #[test]
    fn intentionally_fails_2() {
        assert_eq!(add(2, 2), 99);
    }

    mod nested {
        use super::*;

        #[test]
        fn adds_positives() {
            // Same fn name as the parent module, different path.
            assert_eq!(add(1, 2), 3);
        }

        mod deeper {
            #[test]
            fn deepest() {}
        }
    }

    macro_rules! generate {
        ($($name:ident => $n:expr),* $(,)?) => {
            $(
                #[test]
                fn $name() {
                    assert_eq!(add($n, 1), $n + 1);
                }
            )*
        };
    }

    generate! {
        gen_00 => 0, gen_01 => 1, gen_02 => 2, gen_03 => 3, gen_04 => 4, gen_05 => 5, gen_06 => 6, gen_07 => 7, gen_08 => 8, gen_09 => 9,
        gen_10 => 10, gen_11 => 11, gen_12 => 12, gen_13 => 13, gen_14 => 14, gen_15 => 15, gen_16 => 16, gen_17 => 17, gen_18 => 18, gen_19 => 19,
        gen_20 => 20, gen_21 => 21, gen_22 => 22, gen_23 => 23, gen_24 => 24, gen_25 => 25, gen_26 => 26, gen_27 => 27, gen_28 => 28, gen_29 => 29,
        gen_30 => 30, gen_31 => 31, gen_32 => 32, gen_33 => 33, gen_34 => 34, gen_35 => 35, gen_36 => 36, gen_37 => 37, gen_38 => 38, gen_39 => 39,
    }
}