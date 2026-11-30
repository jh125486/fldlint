package e2e.edge;

import com.launchdarkly.sdk.server.LDClient;
import dev.openfeature.sdk.Client;
import dev.openfeature.sdk.ImmutableContext;
import dev.openfeature.sdk.OpenFeatureAPI;

public class Crlf {
    private final Client client = OpenFeatureAPI.getInstance().getClient("crlf");

    public boolean enabled(LDClient ldClient, String userKey) {
        return client.getBooleanValue("crlf-flag", false, new ImmutableContext(userKey)).booleanValue();
    }
}
