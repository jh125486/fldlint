import { ldClient } from "@e2e/lib";

// The LaunchDarkly client comes from another package by name; only relative
// imports are followed, so the receiver cannot be proven in this file.
export async function beta(userKey: string): Promise<boolean> {
  return await ldClient.boolVariation("beta-ui", { kind: "user", key: userKey }, false);
}
