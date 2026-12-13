from app.math import add


def test_adds_positives():
    assert add(2, 3) == 5


def test_adds_negatives():
    assert add(-1, -2) == -3
