import { ldClient } from "@e2e/lib";

// The LaunchDarkly client comes from another package, so the receiver and the
// OpenFeature binding cannot be proven in this file.
export async function beta(userKey: string): Promise<boolean> {
  return await ldClient.boolVariation("beta-ui", { kind: "user", key: userKey }, false);
}
