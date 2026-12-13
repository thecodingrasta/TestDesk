import pytest

from app.math import add


def test_adds_positives():
    assert add(2, 3) == 5


def test_adds_zero(base):
    assert add(base, 0) == 10


@pytest.mark.parametrize("a,b,expected", [(1, 1, 2), (2, 3, 5), (-1, 1, 0)])
def test_adds_table(a, b, expected):
    assert add(a, b) == expected


@pytest.mark.parametrize("a", [1, 2])
@pytest.mark.parametrize("b", [10, 20, 30])
def test_adds_grid(a, b):
    assert add(a, b) == a + b


@pytest.mark.skip(reason="skipped on purpose")
def test_is_skipped():
    pass


@pytest.mark.xfail(reason="known bug", strict=True)
def test_expected_failure():
    assert add(1, 1) == 3


def test_intentionally_fails_1():
    assert add(1, 1) == 99


def test_intentionally_fails_2():
    assert add(2, 2) == 99


@pytest.mark.parametrize("text", ["naïve café", "日本語", "with space", "[brackets]", "a::b"])
def test_free_text_ids(text):
    assert text


class TestGrouped:
    def test_one(self):
        assert add(1, 2) == 3

    def test_two(self):
        assert add(2, 3) == 5

    class TestNested:
        def test_deep(self):
            assert add(0, 0) == 0