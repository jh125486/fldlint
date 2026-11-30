import { ldClient } from "./local-clients.js";
import { OpenFeature } from "@openfeature/server-sdk";

const client = OpenFeature.getClient();

export async function local(userKey: string): Promise<boolean> {
  return await ldClient.boolVariation("local-ui", { kind: "user", key: userKey }, false);
}
