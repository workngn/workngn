/** The browser downloads the export by itself, because it can be larger than the page could hold. */
export function ExportWorkspace(props: { workspaceId: string }) {
  return (
    <section className="stack">
      <h2>Export</h2>
      <p>
        Download the public channels with their tickets and files, and the list
        of members. You get a zip file with JSON, which other programs can read.
      </p>
      <p>
        Private channels and direct messages are left out, also your own. This
        isn't a backup: an export can't be restored.
      </p>
      <p>
        <a
          className="w-button"
          href={`/api/v1/workspaces/${props.workspaceId}/export`}
          download
        >
          Download export
        </a>
      </p>
    </section>
  );
}
