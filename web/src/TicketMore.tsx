import { useCallback, useEffect, useState } from "react";
import { Button, ChoiceField, Disclosure, Note, TagChoice } from "./design";
import type { TicketLabel } from "./labels";
import type { Live } from "./live";
import type { MemberList, Members } from "./members";
import { Loading } from "./NotLoaded";
import type { ChannelPeopleApi } from "./people";
import type { Choices, Priority as TicketPriority } from "./tickets";
import { priorityWords } from "./ticketWords";
import { useAnswer } from "./useAnswer";
import { personNotes } from "./whoToName";
import "./tickets.css";

export function useAssignees(
  members: Members,
  inside: ChannelPeopleApi["list"],
  channelId: string,
  isPrivate: boolean | undefined,
) {
  return useCallback(async () => {
    const all = await members.list();
    if (!all.ok || isPrivate === false) return all;
    const here = await inside(channelId);
    if (!here.ok) return here;
    const ids = new Set(here.people.map((one) => one.id));
    return {
      ok: true as const,
      members: all.members.filter((one) => ids.has(one.id)),
    };
  }, [members, inside, isPrivate, channelId]);
}

const memberProblem = (answer: MemberList) => !answer.ok;

export function More({
  draft,
  choose,
  labels,
  live,
  assignees,
}: {
  draft: Choices;
  choose: (part: Choices) => void;
  labels: TicketLabel[] | undefined | null;
  live: Live;
  assignees: Members["list"];
}) {
  const { assigneeId, priority = "none", labelIds = [] } = draft;
  const [expanded, setExpanded] = useState(false);
  const [answer, , reload] = useAnswer(assignees, memberProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["members", "channels", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  const people = answer?.ok ? answer.members : [];
  const note = personNotes(people);
  const person = people.find((one) => one.id === assigneeId);
  const missing = assigneeId && !person;
  const chosen = labels?.filter((one) => labelIds.includes(one.id));
  const gone = chosen && chosen.length < labelIds.length;
  const summary = [
    person?.name ?? (assigneeId && "Assignee"),
    priority !== "none" && priorityWords[priority],
    labelIds.length === 1
      ? (chosen?.[0]?.name ?? "1 label")
      : labelIds.length > 1 && `${labelIds.length} labels`,
  ]
    .filter(Boolean)
    .join(", ");
  return (
    <div className="ticket-more">
      <Disclosure
        name={summary ? `More · ${summary}` : "More"}
        onToggle={(event) => setExpanded(event.currentTarget.open)}
      >
        {expanded && (
          <>
            <div className="ticket-choices">
              <ChoiceField
                label="Assignee"
                value={assigneeId ?? ""}
                onChange={(event) => choose({ assigneeId: event.target.value })}
              >
                <option value="">Nobody</option>
                {missing && (
                  <option disabled value={assigneeId}>
                    Unavailable
                  </option>
                )}
                {people.map((one) => (
                  <option key={one.id} value={one.id}>
                    {[one.name, note(one)].filter(Boolean).join(", ")}
                  </option>
                ))}
              </ChoiceField>
              <ChoiceField
                label="Priority"
                value={priority}
                onChange={(event) =>
                  choose({
                    priority: event.target.value as TicketPriority,
                  })
                }
              >
                {Object.entries(priorityWords).map(([value, word]) => (
                  <option key={value} value={value}>
                    {word}
                  </option>
                ))}
              </ChoiceField>
            </div>
            {answer && !answer.ok && (
              <Note kind="problem">{answer.message}</Note>
            )}
            {labels === null ? (
              <Note>Choose a project to see its labels.</Note>
            ) : labels ? (
              <TagChoice
                name="Labels"
                all={labels}
                chosen={labelIds}
                onChange={(labelIds) => choose({ labelIds })}
                empty="This project has no labels yet."
              />
            ) : (
              <Loading />
            )}
            {gone && (
              <Button
                onClick={() =>
                  choose({ labelIds: chosen.map((one) => one.id) })
                }
              >
                Remove deleted labels
              </Button>
            )}
          </>
        )}
      </Disclosure>
      {missing && answer?.ok && (
        <Note kind="problem">
          This person can no longer see the ticket. Choose again under More.
        </Note>
      )}
      {gone && (
        <Note kind="problem">A label was deleted. Remove it under More.</Note>
      )}
    </div>
  );
}
