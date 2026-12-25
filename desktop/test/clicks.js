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

// The same before quitting: the ticket's name says what this person does.
setInterval(() => {
  if (document.getElementById("quit").hidden) return;
  const text = document.getElementById("x-text").textContent;
  if (text.includes(" YES-1.")) document.getElementById("x-yes").click(); // counts only after a second
  if (text.includes(" NO-1.")) document.getElementById("x-no").click();
}, 200);
