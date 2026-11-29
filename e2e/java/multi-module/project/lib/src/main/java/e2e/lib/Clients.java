package e2e.lib;

import com.launchdarkly.sdk.server.LDClient;

/** The shared LaunchDarkly client, used by the app module. */
public final class Clients {
    public static final LDClient LD = new LDClient("sdk-key");

    private Clients() {}
}
