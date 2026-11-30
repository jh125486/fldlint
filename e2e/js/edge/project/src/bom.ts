import { init } from "@launchdarkly/node-server-sdk";
import { OpenFeature } from "@openfeature/server-sdk";

const ldClient = init("sdk-key");
const client = OpenFeature.getClient();

export async function bom(userKey: string): Promise<boolean> {
  return await ldClient.boolVariation("bom-flag", { kind: "user", key: userKey }, false);
}
