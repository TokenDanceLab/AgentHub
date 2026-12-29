import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "AgentHub Desktop",
  identifier: "com.agenthub.desktop",
  version: "0.7.1",
  frontendDist: "internal/frontend/dist",
  out: "build",
});
