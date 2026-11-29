package e2e.plain;

/** No LaunchDarkly usage: this file must stay byte-identical. */
public final class Plain {
    private Plain() {}

    public static String shout(String s) {
        return s.toUpperCase() + "!";
    }
}
