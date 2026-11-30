package e2e.edge;

import com.launchdarkly.sdk.server.LDClient;
import dev.openfeature.sdk.Client;
import dev.openfeature.sdk.ImmutableContext;
import dev.openfeature.sdk.OpenFeatureAPI;

public class Longline {
    private final Client client = OpenFeatureAPI.getInstance().getClient("longline");

    public boolean enabled(LDClient ldClient, String userKey) {
        /* café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 */ return client.getBooleanValue("longline-flag", false, new ImmutableContext(userKey)).booleanValue();
    }
}
