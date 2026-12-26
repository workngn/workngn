// The people in scripts/rehearse-server.sh. They use the server through https as a browser does: with cookies, and
// from the address in PUBLIC_URL. What they know is in /people/state.json, from one step to the next.
import assert from "node:assert/strict";
import { randomBytes, randomUUID } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { setTimeout as sleep } from "node:timers/promises";

const site = "https://chat.example.com";
const stateFile = "/people/state.json";

// A browser of one person.
function browser() {
  let cookie = "";
  async function send(method, path, body, headers = {}) {
    const isFile = body instanceof Uint8Array;
    const answer = await fetch(site + path, {
      method,
      headers: {
        origin: site,
        ...(cookie && { cookie }),
        ...(body && { "content-type": isFile ? "application/octet-stream" : "application/json" }),
        ...headers,
      },
      body: isFile ? body : body && JSON.stringify(body),
    });
    for (const line of answer.headers.getSetCookie()) {
      assert.match(line, /; Secure/, "behind https, the cookie must be Secure");
      cookie = line.split(";")[0];
    }
    return answer;
  }
  return {
    send,
    // ask expects that it works, and returns the answer.
    async ask(method, path, body, headers) {
      const answer = await send(method, path, body, headers);
      const text = await answer.text();
      assert.ok(answer.ok, `${method} ${path}: ${answer.status} ${text}`);
      return text && JSON.parse(text);
    },
    live: (path) => new WebSocket(site.replace("https", "wss") + path, { headers: { cookie, origin: site } }),
  };
}

const signIn = (who, email, password) => who.send("POST", "/api/v1/session", { email, password });

// The live connection of one person. arrives waits until it says something of this kind that nobody has waited for yet.
function listen(who, path) {
  const live = who.live(path);
  const news = [];
  live.addEventListener("message", ({ data }) => news.push(JSON.parse(data)));
  const arrives = async (kind) => {
    for (let i = 0; i < 100; i++) {
      const at = news.findIndex((item) => item.kind === kind);
      if (at >= 0) return news.splice(at, 1)[0];
      await sleep(100);
    }
    assert.fail(`the live connection never said "${kind}"`);
  };
  return { live, arrives };
}

const steps = {
  async begin(setupCode) {
    const plain = await fetch("http://chat.example.com/", { redirect: "manual" });
    assert.equal(plain.headers.get("location"), `${site}/`, "http must lead to https");
    const page = await (await fetch(site)).text();
    const script = page.match(/<script[^>]* src="([^"]+)"/)?.[1];
    assert.ok(script && (await fetch(new URL(script, site))).ok, "the page has no script");

    const password = randomUUID();
    const ana = browser();
    const details = { name: "Ana", email: "ana@example.com", password, setupCode };
    const wrong = await ana.send("POST", "/api/v1/accounts", { ...details, setupCode: "WRONG" });
    assert.equal(wrong.status, 403, "a wrong setup code");
    await ana.ask("POST", "/api/v1/accounts", details);
    const { id } = await ana.ask("POST", "/api/v1/workspaces", { name: "Rehearsal" });
    const workspace = `/api/v1/workspaces/${id}`;
    const channel = await ana.ask("POST", `${workspace}/channels`, { name: "rehearsal" });
    const messages = `${workspace}/channels/${channel.id}/messages`;

    const { code } = await ana.ask("POST", `${workspace}/invitations`);
    const bo = browser();
    const bosPassword = randomUUID();
    const account = await bo.ask("POST", "/api/v1/accounts", {
      name: "Bo", email: "bo@example.com", password: bosPassword, invitation: code,
    });
    await bo.ask("PUT", `${workspace}/channels/${channel.id}/membership`);

    const { live, arrives } = listen(bo, `${workspace}/live?account=${account.id}`);
    await arrives("ready");
    const content = randomBytes(300_000);
    const file = await ana.ask("POST", `${workspace}/files`, content, { "workbench-file-name": "plan.bin" });
    const text = "Everything is here. Grüße";
    await ana.ask("POST", messages, { id: randomUUID(), text, files: [file.id] });
    await arrives("message_sent");
    live.close();
    writeFileSync(stateFile, JSON.stringify({ password, bosPassword, workspace, bo: account.id, messages, text, file: `${workspace}/files/${file.id}`, content: content.toString("base64") }));
    await steps.look();
  },

  // Is everything still there?
  async look() {
    const state = JSON.parse(readFileSync(stateFile, "utf8"));
    const ana = browser();
    const answer = await signIn(ana, "ana@example.com", state.password);
    assert.equal(answer.status, 200, await answer.text());
    assert.ok(JSON.stringify(await ana.ask("GET", state.messages)).includes(state.text), "the message is missing");
    const file = await ana.send("GET", state.file);
    assert.equal(Buffer.from(await file.arrayBuffer()).toString("base64"), state.content, "the file is different");
    console.log("The account, the message and the file are there.");
  },

  // Someone at another address guesses until the server makes them wait. Nobody else must wait then.
  async guess() {
    const statuses = [];
    for (let i = 0; i < 21; i++) {
      statuses.push((await signIn(browser(), `guess${i}@example.com`, "not the password")).status);
    }
    assert.deepEqual(statuses, [...Array(20).fill(401), 429]);
    console.log("After 20 wrong sign-ins, this address has to wait.");
  },

  // What a proxy can get wrong: a quiet live connection, and the largest file.
  async proxy() {
    await steps.look();
    const state = JSON.parse(readFileSync(stateFile, "utf8"));
    const ana = browser();
    const bo = browser();
    assert.equal((await signIn(ana, "ana@example.com", state.password)).status, 200);
    assert.equal((await signIn(bo, "bo@example.com", state.bosPassword)).status, 200);
    const { live, arrives } = listen(bo, `${state.workspace}/live?account=${state.bo}`);
    let closed = false;
    live.addEventListener("close", () => {
      closed = true;
    });
    await arrives("ready");
    const say = (text, files) => ana.ask("POST", state.messages, { id: randomUUID(), text, files });
    await say("Before the quiet time");
    await arrives("message_sent");
    await sleep(125_000);
    assert.ok(!closed, "the live connection was closed while nobody wrote");
    await say("After two quiet minutes");
    await arrives("message_sent");
    assert.ok(!closed, "the live connection was closed");
    console.log("A message arrives at once, also after two quiet minutes on the same connection.");

    const content = randomBytes(25 << 20); // the most that one file can have
    const file = await ana.ask("POST", `${state.workspace}/files`, content, { "workbench-file-name": "largest.bin" });
    await say("The largest file", [file.id]);
    await arrives("message_sent");
    const back = await bo.send("GET", `${state.workspace}/files/${file.id}`);
    assert.equal(back.status, 200);
    assert.ok(content.equals(Buffer.from(await back.arrayBuffer())), "the largest file is different");
    live.close();
    console.log(`A file of exactly ${content.length} bytes went up and came back whole.`);
  },

  async reset() {
    const state = JSON.parse(readFileSync(stateFile, "utf8"));
    const ana = browser();
    await ana.ask("POST", "/api/v1/password-resets", { email: "ana@example.com" });
    let code;
    for (let i = 0; i < 60 && !code; i++) {
      await sleep(500);
      const { messages } = await (await fetch("http://127.0.0.1:8025/api/v1/messages")).json();
      if (!messages.length) continue;
      const email = await (await fetch(`http://127.0.0.1:8025/api/v1/message/${messages[0].ID}`)).json();
      assert.equal(email.To[0].Address, "ana@example.com");
      code = email.Text.match(/https:\/\/chat\.example\.com\/reset-password#(\S+)/)?.[1];
      assert.ok(code, `no link in the email: ${email.Text}`);
    }
    assert.ok(code, "no email came within 30 seconds");
    const password = randomUUID();
    await ana.ask("POST", "/api/v1/password-resets/use", { code, password });
    assert.equal((await signIn(browser(), "ana@example.com", state.password)).status, 401, "the old password still works");
    writeFileSync(stateFile, JSON.stringify({ ...state, password }));
    await steps.look();
  },
};

const [step, ...rest] = process.argv.slice(2);
await steps[step](...rest);
