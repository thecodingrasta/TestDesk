package corpus;

import static org.junit.jupiter.api.Assertions.assertEquals;

import org.junit.jupiter.api.Test;

class ChildTest extends AbstractBaseTest {
    @Test
    void ownPasses() {
        assertEquals(1, Calc.add(0, 1));
    }
}
