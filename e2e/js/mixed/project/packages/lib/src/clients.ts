import { init } from "@launchdarkly/node-server-sdk";
import { OpenFeature } from "@openfeature/server-sdk";

export const ldClient = init("sdk-key");
export const ofClient = OpenFeature.getClient();
