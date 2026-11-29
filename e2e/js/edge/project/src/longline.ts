import { init } from "@launchdarkly/node-server-sdk";
import { OpenFeature } from "@openfeature/server-sdk";

const ldClient = init("sdk-key");
const client = OpenFeature.getClient();

export async function longline(userKey: string): Promise<boolean> {
  /* café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 */ return await ldClient.boolVariation("longline-flag", { kind: "user", key: userKey }, false);
}
