import { init } from "@launchdarkly/node-server-sdk";
import { OpenFeature } from "@openfeature/server-sdk";

const ldClient = init("sdk-key");
const client = OpenFeature.getClient();

export async function latin1(userKey: string): Promise<boolean> {
  return await ldClient.boolVariation("latin1-flag", { kind: "user", key: userKey }, false);
}

// latin1 comment: café
