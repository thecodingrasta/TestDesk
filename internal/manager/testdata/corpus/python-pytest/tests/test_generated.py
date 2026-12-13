import pytest


@pytest.mark.parametrize("n", range(80))
def test_generated(n):
    assert n + 1 == n + 1
