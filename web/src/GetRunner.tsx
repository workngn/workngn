import { Disclosure, Fact } from "./design";
import { releasePage, runnerFiles } from "./runnerFiles";
import { useHealth } from "./useHealth";

/** Says how to get the runner for this server's version. */
export function GetRunner() {
  const health = useHealth();
  return (
    <Disclosure name="How to get the runner">
      <div className="stack">
        {health?.kind === "ok" ? (
          <Where version={health.version} />
        ) : (
          <p>This depends on the server's version. Waiting for its answer…</p>
        )}
      </div>
    </Disclosure>
  );
}

function Where({ version }: { version: string }) {
  const files = runnerFiles(version);
  if (files.length === 0)
    return (
      <>
        <p>
          There is no download yet. With Git and{" "}
          <a
            href="https://go.dev/dl/"
            target="_blank"
            rel="noopener noreferrer"
          >
            Go
          </a>
          , you can build it on your computer from the public code:
        </p>
        <pre className="computers-command">
          <code>
            {[
              "git clone https://github.com/workngn/workngn.git",
              "cd workngn",
              "go build -o bin/workngn-runner ./cmd/runner",
            ].join("\n")}
          </code>
        </pre>
        <p>
          In every command, write the full path of that new file instead of{" "}
          <code>workngn-runner</code>.
        </p>
      </>
    );
  return (
    <>
      <p>
        Download the file for your computer from{" "}
        <a
          href={releasePage(version)}
          target="_blank"
          rel="noopener noreferrer"
        >
          the release
        </a>{" "}
        for Workngn {version}. The guide inside says how to install it.
      </p>
      <div>
        {files.map(({ computer, file }) => (
          <Fact key={file} name={computer}>
            <code>{file}</code>
          </Fact>
        ))}
      </div>
    </>
  );
}
