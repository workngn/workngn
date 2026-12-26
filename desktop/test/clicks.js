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
  if (seen("forbid")) return click("r-yes");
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
setInterval(() => {
  const seen = (id) => !document.getElementById(id).hidden;
  const click = (id) => document.getElementById(id).click();
  const person = document.getElementById("c-workspace").textContent;
  if (!person.startsWith("Key ")) return;
  const field = document.getElementById("y-key");
  // Not in one piece, see pretend/main.go.
  const madeUp = ["sk-ant-api03", "made", "up", "0123456789"].join("-");
  if (seen("computer") && last === "") {
    last = "looks";
    return click("c-setup");
  }
  if (seen("setup")) {
    const buttons = [...document.querySelectorAll("#s-lines button")];
    const wanted = person.endsWith(" delete") ? "Delete" : /^(Add|Replace) key/;
    const button = buttons.find((b) => b.textContent.match(wanted));
    if (last === "looks" && button) {
      last = "opens";
      return button.click();
    }
    const note = document.getElementById("s-note").textContent;
    const clean =
      field.value === "" &&
      !document.documentElement.outerHTML.includes(madeUp);
    // Looks again as a sign that everything is right.
    if (last === "sent" && button && clean && note.startsWith("The key is ")) {
      last = "done";
      click("s-again");
    }
    return;
  }
  if (seen("unkey")) {
    last = "sent";
    return click("d-yes"); // counts only after a second
  }
  if (!seen("key") || person.endsWith(" nobody")) return;
  if (person.endsWith(" cancel")) {
    field.value = madeUp;
    return click("y-back");
  }
  if (person.endsWith(" leave")) {
    field.value = madeUp;
    return ask("own_folders", { open: false });
  }
  // The first try is wrong, and the second one comes only after the window has said so.
  const said = document.getElementById("y-problem").textContent;
  if (last === "opens" || (last === "wrong" && said.startsWith("This isn't"))) {
    field.value = last === "opens" ? "hunter2" : ` ${madeUp}\n`;
    last = last === "opens" ? "wrong" : "sent";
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
  if (seen("unreachable") && !invited)
    document.getElementById("change").click();
  if (!seen("choose") || invited++) return;
  field.value = `${old}/join#MadeUp123`;
  document.getElementById("choose").requestSubmit();
}, 200);
