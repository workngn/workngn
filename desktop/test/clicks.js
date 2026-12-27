/** Clicks on the button that a person sees with these words. One that is hidden, or a second one, never counts. */
function press(words) {
  const found = [...document.querySelectorAll("button")].filter(
    (one) => one.textContent === words && one.getClientRects().length > 0,
  );
  if (found.length === 1) found[0].click();
}

// Only in the test app: answers the question like a person, depending on the email address in it.
setInterval(() => {
  if (document.getElementById("question").hidden) return;
  const email = document.getElementById("q-email").textContent;
  if (email.startsWith("yes@")) document.getElementById("yes").click();
  if (email.startsWith("no@")) document.getElementById("no").click();
}, 200);

// The same for the folders: the workspace's name says what this person does.
let chosen = 0;
setInterval(() => {
  const seen = (id) => !document.getElementById(id).hidden;
  const click = (id) => document.getElementById(id).click();
  const person = document.getElementById("c-workspace").textContent;
  if (person === "Setup" && seen("computer") && !chosen++) click("c-setup");
  if (person === "Keys" && seen("computer") && !chosen++)
    setTimeout(() => ask("own_shortcut", { keys: null }), 3000); // the test may hide the app first
  if (!person.startsWith("Folders ")) return;
  if (seen("computer")) return click("c-folders");
  if (seen("allow")) {
    if (person.endsWith(" yes")) click("a-yes"); // counts only after a second
    if (person.endsWith(" no")) click("a-no");
    if (person.endsWith(" leave")) ask("own_folders", { open: false });
    return;
  }
  if (seen("forbid")) return press("Remove folder");
  if (person.endsWith(" limits")) {
    if (seen("limits")) {
      document.getElementById("l-minutes").value = "30";
      document.getElementById("limits").requestSubmit();
    } else if (!document.getElementById("f-limits").hidden && !chosen++)
      click("f-limits");
    return;
  }
  if (seen("rules")) {
    document.getElementById("u-commands").value = "go vet *";
    return document.getElementById("rules").requestSubmit();
  }
  if (seen("risks")) {
    if (person.endsWith(" save")) click("k-yes"); // counts only after a second
    if (person.endsWith(" go")) ask("own_folders", { open: false });
    return;
  }
  const wanted = person.includes(" rules")
    ? "Rules"
    : person.endsWith(" remove")
      ? "Remove folder"
      : "Choose folder";
  const button = [...document.querySelectorAll("#f-list button")].find((b) =>
    b.textContent.startsWith(wanted),
  );
  if (!button || chosen++) return;
  button.click();
  button.click(); // somebody clicks twice
}, 200);

// The same for the API key. This person looks at the programs first.
let last = "";
let since = 0; // when the form was open for the first time
setInterval(() => {
  const seen = (id) => !document.getElementById(id).hidden;
  const click = (id) => document.getElementById(id).click();
  const person = document.getElementById("c-workspace").textContent;
  if (!person.startsWith("Key ")) return;
  const kimi = person.startsWith("Key Kimi ");
  // The key of a company for OpenCode. Both companies share one place.
  const company = /^Key (OpenAI|Google) /.exec(person)?.[1];
  const field = document.getElementById("y-key");
  // Not in one piece, see pretend/main.go.
  const madeUp = ["sk-ant-api03", "made", "up", "0123456789"].join("-");
  if (seen("computer") && last === "") {
    last = "looks";
    return click("c-setup");
  }
  // This person goes away before the key is saved, and comes back at once or later.
  if (seen("working") && last === "sent" && /away|gone/.test(person)) {
    last = "away";
    since = performance.now();
    return ask("own_folders", { open: false });
  }
  if (seen("computer") && last === "away") {
    if (person.endsWith(" gone") && performance.now() - since < 7000) return;
    last = "sent";
    return click("c-setup");
  }
  if (seen("setup")) {
    const buttons = [...document.querySelectorAll("#s-lines button")];
    const wanted = person.endsWith(" delete") ? "Delete" : /^(Add|Replace) key/;
    const label = (b) => b.ariaLabel ?? b.textContent;
    const button = buttons.find((b) => {
      if (company && !person.endsWith(" delete"))
        return new RegExp(`^(Add|Replace with) ${company} key$`).test(label(b));
      const tool = company ? "(OpenCode)" : kimi ? "(Kimi)" : "";
      return (
        b.textContent.match(wanted) &&
        (tool ? label(b).endsWith(tool) : !label(b).endsWith(")"))
      );
    });
    if (last === "looks" && button) {
      last = "opens";
      return button.click();
    }
    const note = document.getElementById("s-note").textContent;
    // Only this person left before they could read it.
    if (person.includes(" hasty ") && note.startsWith("This isn't")) {
      if (!button) return; // while the app still looks, "Check again" does nothing
      if (last === "sent") click("s-again");
      last = "done";
      return;
    }
    if (last === "sent" && note.startsWith("The app couldn't find out")) {
      last = "done";
      return click("s-coding");
    }
    const clean =
      field.value === "" &&
      !document.documentElement.outerHTML.includes(madeUp);
    // Looks again as a sign that everything is right.
    const done =
      company && !person.endsWith(" delete")
        ? `The key of ${company} for OpenCode is saved `
        : `The key for ${company ? "OpenCode" : kimi ? "Kimi" : "Claude Code"} is `;
    if (last === "sent" && button && clean && note.startsWith(done)) {
      last = "done";
      click("s-again");
    }
    return;
  }
  const text = (id) => document.getElementById(id).textContent;
  if (seen("unkey")) {
    if (text("d-title").includes("Kimi") !== kimi) return;
    if (text("d-text").includes("Moonshot AI") !== kimi) return;
    if (text("d-title").includes("OpenCode") !== Boolean(company)) return;
    last = "sent";
    return click("d-yes"); // counts only after a second
  }
  if (!seen("key") || person.endsWith(" nobody")) return;
  if (text("y-title").includes("Kimi") !== kimi) return;
  if (text("y-text").includes("improve and train") !== kimi) return;
  if (company && !text("y-title").includes(`${company} key for OpenCode`))
    return;
  if (person.endsWith(" cancel")) {
    field.value = madeUp;
    return click("y-back");
  }
  if (person.endsWith(" leave")) {
    field.value = madeUp;
    return ask("own_folders", { open: false });
  }
  since ||= performance.now();
  if (person.endsWith(" patient") && performance.now() - since < 5000) return;
  // The first try is wrong, and the second one comes only after the window has said so.
  const said = document.getElementById("y-problem").textContent;
  if (last === "opens" || (last === "wrong" && said.startsWith("This isn't"))) {
    field.value = last === "opens" ? "hunter2" : ` ${madeUp}\n`;
    last = last === "opens" && !person.includes(" hasty ") ? "wrong" : "sent";
    document.getElementById("key").requestSubmit();
  }
}, 200);

// The page about updates: version 0.2.1 is installed at once, by its button.
setInterval(() => {
  const button = document.getElementById("v-restart");
  if (document.getElementById("updates").hidden || button.hidden) return;
  if (document.getElementById("v-title").textContent.includes("0.2.1"))
    button.click();
}, 200);

// The same for the AI service of OpenCode. This person looks at the programs first too.
let step = "";
setInterval(() => {
  const seen = (id) => !document.getElementById(id).hidden;
  const click = (id) => document.getElementById(id).click();
  const text = (id) => document.getElementById(id).textContent;
  const person = text("c-workspace");
  if (!person.startsWith("Service ")) return;
  if (seen("computer") && step === "") {
    step = "looks";
    return click("c-setup");
  }
  if (seen("setup")) {
    const wanted = person.endsWith(" remove") ? "Remove" : /^(Choose|Change)/;
    const button = [...document.querySelectorAll("#s-lines button")].find((b) =>
      b.textContent.match(wanted),
    );
    if (step === "looks" && button) {
      step = "opens";
      return button.click();
    }
    // Looks again as a sign that the window says how it ended.
    if (
      step === "sent" &&
      button &&
      /^(Saved|Removed)\./.test(text("s-note"))
    ) {
      step = "done";
      click("s-again");
    }
    return;
  }
  if (seen("unservice")) {
    step = "sent";
    return click("n-yes"); // counts only after a second
  }
  if (person.endsWith(" nobody")) return;
  const type = (address) => {
    document.getElementById("v-address").value = address;
    document.getElementById("v-model").value = "coder";
    document.getElementById("service").requestSubmit();
  };
  // This person chooses a company whose key is missing. The app leads to its field, and back to what they typed.
  if (person.includes(" needs")) {
    const company = "https://api.openai.com/v1";
    if (seen("service") && step === "opens" && !seen("v-key")) {
      step = "needs";
      return type(company);
    }
    if (seen("service") && step === "needs" && seen("v-key")) {
      if (text("v-key") !== "Add OpenAI key") return;
      step = "key";
      return click("v-key");
    }
    if (seen("key") && step === "key") {
      step = "back";
      if (person.endsWith(" back")) return click("y-back");
      const key = ["sk-ant-api03", "made", "up", "0123456789"].join("-");
      document.getElementById("y-key").value = key;
      return document.getElementById("key").requestSubmit();
    }
    const saved = text("v-note").startsWith(
      "The key of OpenAI for OpenCode is",
    );
    if (
      seen("service") &&
      step === "back" &&
      document.getElementById("v-address").value === company &&
      document.getElementById("v-model").value === "coder" &&
      !seen("v-key") &&
      saved === !person.endsWith(" back")
    ) {
      step = "done";
      click("v-back");
    }
    return;
  }
  if (seen("service")) {
    if (person.endsWith(" cancel")) return click("v-back");
    if (step === "opens") {
      step = "wrong";
      return type("http://example.com");
    }
    // The second try comes only after the window has said what is wrong, and still shows what was typed.
    const kept = document.getElementById("v-address").value;
    if (step === "wrong" && text("v-problem") === "Not here." && kept) {
      step = "right";
      type("http://localhost:11434/v1");
    }
    return;
  }
  if (!seen("trust")) return;
  if (person.endsWith(" leave")) return ask("own_folders", { open: false });
  if (person.endsWith(" no")) return click("t-no");
  const full =
    text("t-address") === "http://127.0.0.1:11434/v1" &&
    text("t-model") === "coder" &&
    text("t-risks").includes("It reads everything.") &&
    seen("t-silent");
  if (!full) return;
  step = "sent";
  click("t-yes"); // counts only after a second
}, 200);

// The same for the coding tools. The workspace's name says what this person does.
let way = "";
setInterval(() => {
  const seen = (id) => !document.getElementById(id).hidden;
  const click = (id) => document.getElementById(id).click();
  const text = (id) => document.getElementById(id).textContent;
  const person = text("c-workspace");
  if (!person.startsWith("Tools ")) return;
  if (seen("computer") && way === "") {
    way = "looks";
    return click("c-setup");
  }
  if (seen("setup") && way === "looks" && seen("s-coding")) {
    way = "lists";
    return click("s-coding");
  }
  if (person === "Tools approve" || person === "Tools forget") {
    const approve = person === "Tools approve";
    if (seen("coding") && seen("o-codex")) {
      if (way === "lists") {
        way = "opens";
        document.getElementById("o-ticket").value = "APP-1";
        return click(approve ? "o-approve" : "o-forget");
      }
      if (way === "sent" && text("o-text") === "It worked.") {
        way = "done";
        click("o-again");
      }
    }
    if (
      seen("tool") &&
      text("m-title") ===
        (approve ? "Approve APP-1 for Codex?" : "Forget the Codex sign-in?") &&
      text("m-risks").includes("Only this connection.")
    ) {
      way = "sent";
      click("m-yes");
    }
    return;
  }
  if (seen("coding")) {
    const wanted = {
      all: "Connect all…",
      leave: "Disconnect Claude Code",
    }[person.slice(6)];
    const button = [...document.querySelectorAll("#coding button")].find(
      (b) =>
        !b.hidden &&
        (b.getAttribute("aria-label") ?? b.textContent) ===
          (wanted ?? "Connect Codex"),
    );
    if (way === "lists" && button) {
      way = "opens";
      return button.click();
    }
    // Looks again as a sign that the window says how it ended.
    if (way === "sent" && button && text("o-text") === "It worked.") {
      way = "done";
      click("o-again");
    }
    return;
  }
  if (seen("untool")) {
    way = "sent";
    return click("e-yes"); // counts only after a second
  }
  if (!seen("tool") || person.endsWith(" nobody")) return;
  if (person.endsWith(" away")) return ask("own_folders", { open: false });
  if (person.endsWith(" no")) return click("m-no");
  // Yes to Codex and no to OpenCode, and only if each question stands there in full.
  if (text("m-title").endsWith(" OpenCode?")) {
    way = "sent";
    return click("m-no");
  }
  const full =
    text("m-title") === "May agents on this computer use Codex?" &&
    text("m-version") === "Version 0.142.0" &&
    text("m-problem") === "There is no key." &&
    text("m-risks").includes("It reads everything.") &&
    text("m-risks").includes("It costs money.");
  if (!full) return;
  way = "sent";
  click("m-yes"); // counts only after a second
}, 200);

// The same before quitting: the ticket's name says what this person does.
setInterval(() => {
  if (document.getElementById("quit").hidden) return;
  const text = document.getElementById("x-text").textContent;
  if (text.includes(" YES-1.")) document.getElementById("x-yes").click(); // counts only after a second
  if (text.includes(" NO-1.")) document.getElementById("x-no").click();
}, 200);

// Somebody whose server doesn't answer at "localhost" enters an invite link of the same server instead.
let invited = 0;
setInterval(() => {
  const seen = (id) => !document.getElementById(id).hidden;
  const field = document.getElementById("address");
  const old = document.querySelector("#unreachable .address").textContent;
  if (!old.startsWith("http://localhost:")) return;
  // If it still doesn't answer, they try Workngn on this computer: see below.
  if (seen("places") && !invited) press("Connect to another server");
  if (!seen("choose") || invited++) return;
  field.value = `${old}/join#MadeUp123`;
  document.getElementById("choose").requestSubmit();
}, 200);

// The list of servers: somebody takes one out and opens another, or goes back to this computer.
setInterval(() => {
  if (document.getElementById("servers").hidden) return;
  const button = (words) =>
    [...document.querySelectorAll("#s-servers button")].find((one) =>
      one.getAttribute("aria-label").startsWith(words),
    );
  if (button("Remove https://here.invalid"))
    return button("Open This computer").click();
  (
    button("Remove https://old.invalid") ??
    (button("Remove http://localhost:") && button("Open http://localhost:"))
  )?.click();
}, 500);

// Workngn on this computer: this person chooses it, forgets the name at first, and tries again if the server says so.
let tries = 0;
setInterval(() => {
  const seen = (id) => !document.getElementById(id).hidden;
  // This one waits at the first screen, or tries the old address again.
  const gone = document.querySelector("#p-gone .address").textContent;
  if (seen("places") && gone.startsWith("http://127.0.0.2:")) return;
  if (seen("places") && gone.startsWith("http://127.0.0.1:"))
    return press("Try again");
  if (seen("places") && (invited || !gone.startsWith("http://localhost:"))) {
    press("Use it on this computer");
    return press("Open your workspace on this computer");
  }
  const far = document.querySelector("#unreachable .address").textContent;
  if (seen("unreachable") && far === "https://switch.invalid")
    return press("Use Workngn on this computer");
  if (seen("name")) {
    // Somebody who changes their mind: "TEAM" and the address of a team's server.
    const [, team] =
      /^TEAM (.*)/.exec(document.getElementById("n-problem").textContent) ?? [];
    if (team) {
      if (tries !== "team") ask("own_open", { address: team });
      tries = "team";
      return;
    }
    document.getElementById("n-name").value = tries++ ? "Ana" : " ";
    document.getElementById("name").requestSubmit();
  }
  if (
    seen("fault") &&
    document.getElementById("t-more").textContent.includes("AGAIN")
  )
    document.getElementById("t-again").click();
}, 500);

// Somebody saves a backup, and opens the one whose size says so: 1.1 MB. The page also has to say what isn't in it. They change their mind once.
let minds = 0;
setInterval(() => {
  const seen = (id) => !document.getElementById(id).hidden;
  const click = (id) => document.getElementById(id).click();
  if (seen("restore")) return press(minds++ ? "Open backup" : "Cancel"); // a yes counts only after a second
  if (!seen("backups")) return;
  // With the real server, the size is another one. There, they open what they have just saved.
  const real = document.querySelector("#b-result .path")?.textContent;
  const saved = document.getElementById("b-result").textContent;
  const row = [...document.querySelectorAll("#backups li")].find(
    (one) =>
      (one.textContent.includes("1.1 MB, 2 uploaded files") &&
        one.textContent.includes("3 uploaded files aren't in it.") &&
        (!saved || saved.includes("3 uploaded files aren't in it."))) ||
      real?.includes("/Workngn Local/backups/saved-"),
  );
  if (row) return row.querySelector("button").click();
  if (!saved) click("b-save");
}, 200);

// Somebody forgot their password. They open their account, or choose a new password if the answer says "NEW".
let forgot = "";
setInterval(() => {
  if (document.getElementById("forgotten").hidden) return;
  const problem = document.getElementById("lost-problem").textContent;
  const next = problem.includes("NEW")
    ? "Choose a new password"
    : "Open my account";
  if (forgot === next || (problem && next === "Open my account")) return;
  forgot = next;
  press(next);
}, 200);
