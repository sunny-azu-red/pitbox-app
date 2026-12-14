import { defineConfig, devices } from "@playwright/test";
import * as os from "node:os";
import * as path from "node:path";

// Each project gets its own server and its own throwaway Postgres schema
// (e2e_*), which is dropped and re-created on start. Database credentials
// come from ../.env or the environment, exactly like the app.
const goBin = path.join(os.homedir(), ".local", "go", "bin");
function server(port: number, schema: string) {
  const binary = path.join("bin", `pitbox-${schema}`);
  return {
    command: `go build -o ${binary} ./cmd/pitbox && ./${binary} -reset-schema`,
    cwd: "..",
    url: `http://127.0.0.1:${port}/healthz`,
    reuseExistingServer: false,
    timeout: 120_000,
    stdout: "ignore" as const,
    stderr: "pipe" as const,
    env: {
      PATH: `${goBin}:${process.env.PATH}`,
      HOST: "127.0.0.1",
      PORT: String(port),
      DB_SCHEMA: schema,
    },
  };
}

export default defineConfig({
  testDir: "./tests",
  fullyParallel: false,
  workers: 3, // one per project; each has its own server and schema
  forbidOnly: !!process.env.CI,
  // No retries: the tests run in order against one schema, so a retry of a
  // later test would start from a state the earlier ones already changed.
  retries: 0,
  // A test's time limit. CI's runner runs the suite two to three times
  // slower than a development machine, and a sweep of every page measures
  // a lot, so there a test gets 60 s; locally 30 s, so a test that grows
  // towards CI's limit fails here first.
  timeout: process.env.CI ? 60_000 : 30_000,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  use: {
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
  // Chrome is the target (AGENTS.md): a 2K screen, the laptop-sized window
  // it is mostly used in, and a Pixel 9 Pro.
  projects: [
    {
      name: "desktop",
      use: { ...devices["Desktop Chrome"], baseURL: "http://127.0.0.1:18080", viewport: { width: 2560, height: 1440 } },
    },
    {
      name: "laptop",
      use: { ...devices["Desktop Chrome"], baseURL: "http://127.0.0.1:18081", viewport: { width: 1360, height: 900 } },
    },
    {
      name: "mobile",
      use: { ...devices["Pixel 9 Pro"], baseURL: "http://127.0.0.1:18082" },
    },
  ],
  webServer: [server(18080, "e2e_desktop"), server(18081, "e2e_laptop"), server(18082, "e2e_mobile")],
});
