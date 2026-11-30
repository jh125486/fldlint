package e2e.edge;

import com.launchdarkly.sdk.LDContext;
import com.launchdarkly.sdk.server.LDClient;
import dev.openfeature.sdk.Client;
import dev.openfeature.sdk.OpenFeatureAPI;

public class Bom {
    private final Client client = OpenFeatureAPI.getInstance().getClient("bom");

    public boolean enabled(LDClient ldClient, String userKey) {
        return ldClient.boolVariation("bom-flag", LDContext.create(userKey), false);
    }
}
