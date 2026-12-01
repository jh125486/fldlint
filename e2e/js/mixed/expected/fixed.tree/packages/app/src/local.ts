import { ldClient } from "./local-clients.js";
import { OpenFeature } from "@openfeature/server-sdk";

const client = OpenFeature.getClient();

export async function local(userKey: string): Promise<boolean> {
  return await client.getBooleanValue("local-ui", false, { targetingKey: userKey });
}
