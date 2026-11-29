import { init } from "@launchdarkly/node-server-sdk";
import { OpenFeature } from "@openfeature/server-sdk";

const ldClient = init("sdk-key");
const client = OpenFeature.getClient();

export async function latin1(userKey: string): Promise<boolean> {
  return await client.getBooleanValue("latin1-flag", false, { targetingKey: userKey });
}

// latin1 comment: caf�
