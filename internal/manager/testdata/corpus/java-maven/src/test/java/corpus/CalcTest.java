package corpus;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.stream.Stream;
import org.junit.jupiter.api.Disabled;
import org.junit.jupiter.api.DynamicTest;
import org.junit.jupiter.api.Nested;
import org.junit.jupiter.api.RepeatedTest;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.TestFactory;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

class CalcTest {
    @Test
    void adds() {
        assertEquals(5, Calc.add(2, 3));
    }

    @Test
    void addsZero() {
        assertEquals(7, Calc.add(7, 0));
    }

    @Test
    @Disabled("skipped on purpose")
    void disabledOnPurpose() {
    }

    @Test
    void failsOnPurpose() {
        assertEquals(99, Calc.add(1, 1));
    }

    @ParameterizedTest
    @ValueSource(ints = {1, 2, 3})
    void positives(int n) {
        assertTrue(Calc.add(n, 1) > 0);
    }

    @RepeatedTest(2)
    void repeated() {
        assertEquals(3, Calc.add(1, 2));
    }

    @TestFactory
    Stream<DynamicTest> dynamic() {
        return Stream.of(
            DynamicTest.dynamicTest("one", () -> assertEquals(2, Calc.add(1, 1))),
            DynamicTest.dynamicTest("two", () -> assertEquals(4, Calc.add(2, 2))));
    }

    // A helper that looks like a test but carries no annotation.
    void helper() {
    }

    @Nested
    class Inner {
        @Test
        void nestedPasses() {
            assertEquals(3, Calc.add(1, 2));
        }
    }
}
