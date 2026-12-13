using Lib;
using NUnit.Framework;

namespace Legacy.Nunit;

[TestFixture]
public class LegacyTests
{
    [Test] public void Adds_Two_Numbers() => Assert.That(Calculator.Add(2, 3), Is.EqualTo(5));
    [Test] public void Intentionally_Fails() => Assert.That(Calculator.Add(1, 1), Is.EqualTo(99));
    [Test, Ignore("ignored on purpose")] public void Ignored_On_Purpose() { }

    [TestCase(1, 2, 3)]
    [TestCase(5, 5, 10)]
    [TestCase(0, 0, 0)]
    public void Adds_Cases(int a, int b, int expected) => Assert.That(Calculator.Add(a, b), Is.EqualTo(expected));

    [TestCase("a.b.c")]
    [TestCase("x:y")]
    public void Separators_In_Arguments(string value) => Assert.That(value, Is.Not.Empty);
}