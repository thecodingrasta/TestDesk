package corpus;

import static org.junit.jupiter.api.Assertions.assertEquals;

import org.junit.jupiter.api.Test;

abstract class AbstractBaseTest {
    @Test
    void inheritedPasses() {
        assertEquals(10, Calc.add(4, 6));
    }
}
