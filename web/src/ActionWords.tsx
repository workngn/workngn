import "./ConnectedToolsPage.css";
import type { ToolAction } from "./connectedTools";
import { Disclosure } from "./design";

/** What a tool says about one of its actions: two lines, and everything behind a button. */
export function ActionWords({ action }: { action: ToolAction }) {
  const words = action.description || "No description.";
  return (
    <>
      <p className="tools-short">{words}</p>
      <Disclosure name="Everything the tool says">
        <p className="tools-words">{words}</p>
        {action.fields.length > 0 && (
          <ul className="tools-fields">
            {action.fields.map((field) => (
              <li key={field.name}>
                <code>{field.name}</code>
                {field.required ? " (required)" : ""}
                {field.description && `: ${field.description}`}
              </li>
            ))}
          </ul>
        )}
        {action.definition && (
          <pre className="tools-definition">{action.definition}</pre>
        )}
      </Disclosure>
    </>
  );
}
