import { Agent } from "node:http";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

// scripts/dev.sh sets both, so that several copies of the project can run at once.
const { SERVER_PORT = "8080", PAGE_PORT = "5173" } = process.env;

// Keeps connections to the Go server open, and uses them again. With a new one for every request,
// the browser tests could use up the computer's ports. The server ends them after 30 seconds, so
// we end them sooner: otherwise a request could go out on one that is just closing.
const agent = new Agent({ keepAlive: true, timeout: 10_000 });

export default defineConfig({
  plugins: [react()],
  build: {
    target: "baseline-widely-available",
    // cmd/licenses reads this list of packages. The server never sends it.
    license: { fileName: ".vite/licenses.json" },
  },
  server: {
    host: "127.0.0.1", // only this computer can connect
    port: Number(PAGE_PORT),
    strictPort: true, // stop if the port is taken, instead of quietly using another
    // Questions for the Go server. "ws" also passes on the live connection.
    proxy: {
      "/api": { target: `http://127.0.0.1:${SERVER_PORT}`, ws: true, agent },
    },
  },
  test: { include: ["src/**/*.test.ts"] }, // Playwright runs the ones in e2e/
});
