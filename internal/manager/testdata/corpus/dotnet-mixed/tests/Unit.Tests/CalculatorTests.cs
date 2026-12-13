using Lib;
using Xunit;

namespace Unit.Tests;

public class CalculatorTests
{
    [Fact] public void Adds_Two_Numbers() => Assert.Equal(5, Calculator.Add(2, 3));
    [Fact] public void Adds_Zero() => Assert.Equal(7, Calculator.Add(7, 0));
    [Fact(Skip = "skipped on purpose")] public void Skipped_On_Purpose() { }
    [Fact] public void Intentionally_Fails_1() => Assert.Equal(99, Calculator.Add(1, 1));
    [Fact] public void Intentionally_Fails_2() => Assert.Equal(99, Calculator.Add(2, 2));

    [Theory]
    [InlineData(1, 1, 2)]
    [InlineData(2, 3, 5)]
    [InlineData(-1, 1, 0)]
    [InlineData(10, 20, 30)]
    public void Adds_Theory(int a, int b, int expected) => Assert.Equal(expected, Calculator.Add(a, b));

    // Free-text arguments: words that look like build diagnostics must stay tests.
    [Theory]
    [InlineData("error: file not found")]
    [InlineData("warning: deprecated -> use other")]
    [InlineData("C:\\path\\app.dll")]
    [InlineData("O'Brien [admin] \"quoted\"")]
    public void Messages_Are_Free_Text(string message) => Assert.False(string.IsNullOrEmpty(message));

    // A long argument is truncated by the adapter with an ellipsis marker.
    [Theory]
    [InlineData("This is a deliberately very long argument that the test adapter truncates in its display name so the row never closes its parenthesis cleanly")]
    public void Long_Argument_Is_Truncated(string text) => Assert.NotEmpty(text);

    // Tests of text handling put invisible format characters in their arguments.
    [Theory]
    [InlineData("\u200bzero width space")]
    [InlineData("\ufeffbyte order mark")]
    [InlineData("line one\nline two")]
    public void Invisible_Characters_Are_Test_Text(string text) => Assert.NotEmpty(text);
    [Theory(DisplayName = "Custom display name (with brackets) [ok]")]
    [InlineData(1)]
    [InlineData(2)]
    public void Display_Name_Is_Free_Text(int n) => Assert.True(n > 0);
}

public class SecondFixture
{
    [Fact] public void Same_Name_In_Another_Class() => Assert.True(true);
}

public abstract class GenericBase<T>
{
    [Fact] public void Generic_Base_Test() => Assert.True(true);
}

public class ClosedOverInt : GenericBase<int> { }

public class ClosedOverString : GenericBase<string> { }