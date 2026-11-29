package e2e.edge;

import com.launchdarkly.sdk.LDContext;
import com.launchdarkly.sdk.server.LDClient;
import dev.openfeature.sdk.Client;
import dev.openfeature.sdk.OpenFeatureAPI;

public class Latin1 {
    private final Client client = OpenFeatureAPI.getInstance().getClient("latin1");

    public boolean enabled(LDClient ldClient, String userKey) {
        return ldClient.boolVariation("latin1-flag", LDContext.create(userKey), false);
    }
    // latin1 comment: café
}
