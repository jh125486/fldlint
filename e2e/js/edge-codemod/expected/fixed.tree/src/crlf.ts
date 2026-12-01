import { init } from "@launchdarkly/node-server-sdk";
import { OpenFeature } from "@openfeature/server-sdk";

const ldClient = init("sdk-key");
const client = OpenFeature.getClient();

export async function crlf(userKey: string): Promise<boolean> {
  return await client.getBooleanValue("crlf-flag", false, { targetingKey: userKey });
}
