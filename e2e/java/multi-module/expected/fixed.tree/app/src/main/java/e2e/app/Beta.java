package e2e.app;

import dev.openfeature.sdk.Client;
import dev.openfeature.sdk.ImmutableContext;
import dev.openfeature.sdk.OpenFeatureAPI;
import e2e.lib.Clients;

public class Beta {
    private final Client client = OpenFeatureAPI.getInstance().getClient("beta");

    /** The LaunchDarkly client comes from the lib module. */
    public boolean betaEnabled(String userKey) {
        return client.getBooleanValue("beta-ui", false, new ImmutableContext(userKey)).booleanValue();
    }
}
