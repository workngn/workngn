import type { ReactNode } from "react";
import { Button, Icon } from "./design";
import type { Live } from "./live";
import type { Members } from "./members";
import { TicketChoices } from "./TicketFields";
import { TicketLabels } from "./TicketLabels";
import type { Ticket, TicketChanges, TicketResult, Tickets } from "./tickets";

export function TicketRowEditor({
  ticket,
  name,
  api,
  live,
  show,
  reload,
  assignees,
  open,
  toggle,
  agentLink,
  children,
  myWork,
}: {
  ticket: Ticket;
  name: string;
  api: Tickets;
  live: Live;
  show: (ticket: Ticket) => void;
  reload: () => void;
  assignees: Members["list"] | undefined;
  open: boolean;
  toggle: () => void;
  agentLink: ReactNode;
  children: ReactNode;
  myWork?: boolean;
}) {
  async function save(changes: TicketChanges): Promise<TicketResult> {
    const { id } = ticket;
    // Nobody is asked here before an agent stops, and one that still waits would stop without a word.
    // So if somebody has just given the ticket to an agent, only its page can change this.
    if (changes.status !== undefined || changes.assigneeId !== undefined) {
      const now = await api.get(id);
      if (!now.ok) return now;
      if (now.ticket.assignee?.kind === "agent") {
        show(now.ticket);
        return { ok: false, message: "An agent has this ticket now." };
      }
    }
    const result = await api.change(id, changes);
    if (result.ok) show(result.ticket);
    else reload();
    return result;
  }

  return (
    <>
      <div className="ticket-row">
        {children}
        {assignees && (
          <Button
            kind="quiet"
            aria-label={`Change ${name}`}
            aria-expanded={open}
            onClick={toggle}
            onKeyDown={(event) => {
              if (event.key === "Escape" && open) toggle();
            }}
          >
            <Icon name="more" />
          </Button>
        )}
      </div>
      {assignees && open && (
        <fieldset
          className="ticket-row-fields"
          aria-label={name}
          onKeyDown={(event) => {
            if (event.key === "Escape") {
              event.stopPropagation();
              toggle();
            }
          }}
        >
          <TicketChoices
            inList
            ticket={ticket}
            send={save}
            latest={{
              retryRefused: myWork,
              get: () => api.get(ticket.id),
              show,
            }}
            assignees={assignees}
            live={live}
            agentLink={agentLink}
          />
          {myWork && (
            <TicketLabels
              inRow
              ticket={ticket}
              api={api}
              live={live}
              readOnly={false}
              send={save}
            />
          )}
        </fieldset>
      )}
    </>
  );
}
