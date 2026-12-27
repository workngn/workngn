import { expect } from "@playwright/test";
import { link, main } from "./agentPages";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { serverPort } from "./worker";

/**
 * A computer that only talks to the server the way the runner does. It answers questions from a
 * channel with whatever the test says, so no agent works.
 */
export function pretendComputer() {
  // The same kind of key as the runner's: 26 characters of these 32.
  const signs = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const key = [...crypto.getRandomValues(new Uint8Array(26))]
    .map((byte) => signs[byte % 32])
    .join("");
  async function send(method: string, path: string, body?: unknown) {
    const reply = await fetch(
      `http://127.0.0.1:${serverPort}/api/v1/runner/${path}`,
      {
        method,
        headers: {
          Authorization: `Bearer ${key}`,
          "Content-Type": "application/json",
        },
        ...(body !== undefined && { body: JSON.stringify(body) }),
      },
    );
    const text = await reply.text();
    expect(reply.ok, `${method} ${path}: ${reply.status} ${text}`).toBe(true);
    return text ? JSON.parse(text) : undefined;
  }

  let count = 0;
  return {
    async runTicket(
      project: string,
      ticket: string,
      outcome: "ask" | "limit" | "fail" | "finish",
    ) {
      const { run } = await send("POST", "claims", {
        question: { start: 1, count: ++count },
        claim: crypto.randomUUID(),
        projects: [project],
        places: 1,
        goesOn: true,
      });
      expect(run?.ticket).toBe(ticket);
      const result = {
        stretch: run.stretch.number,
        state:
          outcome === "fail"
            ? "failed"
            : outcome === "limit"
              ? "stopped"
              : "finished",
        reason:
          outcome === "fail"
            ? "no-copy"
            : outcome === "limit"
              ? "cost-limit"
              : "",
        detail: "",
        version: "",
        model: "",
        cost: 0,
        costKnown: true,
        ...(outcome === "finish" || outcome === "ask"
          ? {
              work: {
                folder: ticket,
                branch: `agent/${ticket}`,
                commit: "abc",
                saved: true,
                files: 1,
                hidden: 0,
                leftOut: [],
                secret: [],
                hooks: [],
                unclear: [],
              },
            }
          : {}),
      };
      if (outcome === "ask")
        await send("POST", `runs/${run.id}/pause`, {
          question: { text: "Which account?", choices: ["Old", "New"] },
          result,
        });
      else await send("POST", `runs/${run.id}/end`, result);
    },
    /** Connects as the person's computer. */
    async connect(person: Person) {
      const { code } = await send("POST", "pairing", {
        name: "Bos-MacBook",
        system: "macOS",
        version: "1.0.0",
      });
      await openMenu(person.page);
      await link(person, "Computers").click();
      await link(person, "Connect a computer").click();
      await person.page.getByLabel("Code").fill(code);
      await person.button("Check code").click();
      await person.button("Connect computer").click();
      // The page asks the computer first.
      await expect
        .poll(async () => (await send("GET", "pairing")).asked?.name)
        .toBe(person.name);
      await send("POST", "pairing/answer", { connect: true });
      await expect(main(person)).toContainText("is connected");
    },
    /** Says which folders its owner approved there, and whether agents may answer about them. */
    async approve(answers: boolean, ...projectIds: string[]) {
      const folders = projectIds.map((projectId) => ({
        approvalId: crypto.randomUUID(),
        projectId,
        name: "web-app",
        answers,
      }));
      await send("PUT", "folders", { folders });
    },
    /** The result of checking for Claude Code. */
    reportClaude: (state: "missing" | "found") =>
      send("PUT", "tools", {
        git: "ready",
        tools: [{ tool: "claude", state, version: "", key: "unsupported" }],
      }),
    /** Takes the question that waits. */
    async take(...projects: string[]) {
      const { answer } = await send("POST", "answers/take", { projects });
      expect(answer, "a question waits").toBeDefined();
      return answer as {
        id: string;
        thread: { author: string; text: string }[];
      };
    },
    answer: (id: string, text: string) =>
      send("POST", `answers/${id}/end`, {
        ...ended,
        state: "answered",
        text,
        branch: "main",
        commit: "3f2a91c",
        cost: 0.05,
      }),
    fail: (id: string, reason: string) =>
      send("POST", `answers/${id}/end`, { ...ended, state: "failed", reason }),
  };
}

const ended = {
  reason: "",
  text: "",
  cut: false,
  branch: "",
  commit: "",
  cost: 0,
  costKnown: true,
  seconds: 9,
};
