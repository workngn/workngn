import { StrictMode, useState, useSyncExternalStore } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router";
import { App } from "./App";
import { describeBreak } from "./breaking";
import { HelpBeside } from "./CopyDetails";
import { focusOnClick } from "./clickFocus";
import { Button, Note, ProblemHelp } from "./design";
import { insideApp } from "./desktopApp";
import { messagePlace } from "./outbox";
import { remembered } from "./remembered";
import { SafetyNet, UnsentContext } from "./SafetyNet";
import "./pageStyles"; // before styles.css
import "./styles.css";
import { watchBack } from "./closeWithBack";
import { applyTheme, readTheme, watchTheme } from "./theme";
import { watchTouch } from "./touch";
import { createUnsaved } from "./unsaved";

const root = document.getElementById("root");
if (!root) throw new Error("index.html has no element with the id root");

applyTheme(readTheme()); // before anything is drawn
watchTheme(applyTheme);
watchTouch();
focusOnClick();

watchBack();
// Reloading closes the picture. Remove its Back step too.
if (window.history.state?.largePicture) window.history.back();

// Outside of everything that is drawn, so it survives if that breaks.
const unsaved = createUnsaved();
// Closing or reloading the tab would lose what isn't sent or saved, so the browser asks first.
window.addEventListener("beforeunload", (event) => {
  if (!unsaved.isEmpty()) event.preventDefault();
});
const unsent = { isEmpty: unsaved.isEmpty, beforeBreak: () => () => {} };

function StorageWarning() {
  const failed = useSyncExternalStore(remembered.onFailure, remembered.failed);
  const [closed, close] = useState(false);
  if (!failed || closed) return null;
  return (
    <div role="alert" className="storage-warning">
      <Note kind="warning">
        This {insideApp() ? "app" : "browser"} couldn't save a change. Drafts
        and settings may be lost when you reload or close this {messagePlace()}.{" "}
        <Button onClick={() => close(true)}>Dismiss</Button>
      </Note>
    </div>
  );
}

createRoot(root, {
  // React would write the whole error, and that can quote what people wrote.
  onCaughtError: (error, { componentStack, errorBoundary }) => {
    const part =
      errorBoundary instanceof SafetyNet ? errorBoundary.props.name : undefined;
    console.error(describeBreak(error, part, componentStack));
  },
  onUncaughtError: (error, { componentStack }) =>
    console.error(describeBreak(error, undefined, componentStack)),
}).render(
  <StrictMode>
    <StorageWarning />
    <UnsentContext value={unsent}>
      <SafetyNet name="the whole page" size="page">
        <BrowserRouter>
          <ProblemHelp value={HelpBeside}>
            <App unsaved={unsaved} />
          </ProblemHelp>
        </BrowserRouter>
      </SafetyNet>
    </UnsentContext>
  </StrictMode>,
);
