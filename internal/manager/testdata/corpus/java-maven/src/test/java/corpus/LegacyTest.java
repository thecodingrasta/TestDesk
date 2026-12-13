package corpus;

import static org.junit.Assert.assertEquals;

import org.junit.Ignore;
import org.junit.Test;

public class LegacyTest {
    @Test
    public void legacyPasses() {
        assertEquals(2, Calc.add(1, 1));
    }

    @Ignore("skipped on purpose")
    @Test
    public void legacyIgnored() {
    }
}
