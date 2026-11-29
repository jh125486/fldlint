package e2e.edge;

import com.launchdarkly.sdk.server.LDClient;
import dev.openfeature.sdk.Client;
import dev.openfeature.sdk.ImmutableContext;
import dev.openfeature.sdk.OpenFeatureAPI;

public class Latin1 {
    private final Client client = OpenFeatureAPI.getInstance().getClient("latin1");

    public boolean enabled(LDClient ldClient, String userKey) {
        return client.getBooleanValue("latin1-flag", false, new ImmutableContext(userKey)).booleanValue();
    }
    // latin1 comment: caf�
}
