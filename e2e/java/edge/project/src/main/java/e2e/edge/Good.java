package e2e.edge;

import com.launchdarkly.sdk.LDContext;
import com.launchdarkly.sdk.server.LDClient;
import dev.openfeature.sdk.Client;
import dev.openfeature.sdk.OpenFeatureAPI;

public class Good {
    private final Client client = OpenFeatureAPI.getInstance().getClient("good");

    public boolean enabled(LDClient ldClient, String userKey) {
        return ldClient.boolVariation("good-flag", LDContext.create(userKey), false);
    }
}
