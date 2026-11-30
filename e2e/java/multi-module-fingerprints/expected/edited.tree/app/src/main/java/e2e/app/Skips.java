// An unrelated edit that moves every line down.

package e2e.app;

import com.launchdarkly.sdk.LDContext;
import com.launchdarkly.sdk.server.LDClient;
import dev.openfeature.sdk.Client;
import dev.openfeature.sdk.OpenFeatureAPI;

public class Skips {
    private final Client client = OpenFeatureAPI.getInstance().getClient("skips");

    public boolean first(LDClient ld, String flagKey, String userKey) {
        return ld.boolVariation(flagKey, LDContext.create(userKey), false);
    }

    public boolean second(LDClient ld, String flagKey, String userKey) {
        return ld.boolVariation(flagKey, LDContext.create(userKey), false);
    }

    public Object detail(LDClient ld, String userKey) {
        return ld.boolVariationDetail("detail-flag", LDContext.create(userKey), false);
    }
}
