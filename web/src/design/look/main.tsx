// The page for looking at every part. Open it while "make dev" runs:
// http://127.0.0.1:<page port>/src/design/look/index.html
// "vite build" only builds web/index.html, so this page is never in the product.
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "../fonts.css";
import "../tokens.css";
import "../base.css";
import "../parts.css";
import "./look.css";
import { BoardExample, Gallery } from "./Gallery";

const root = document.getElementById("root");
if (!root) throw new Error("The page has no place to draw in");
createRoot(root).render(
  <StrictMode>
    {window.location.hash === "#board" ? (
      <main className="look-board">
        <BoardExample />
      </main>
    ) : (
      <Gallery />
    )}
  </StrictMode>,
);
