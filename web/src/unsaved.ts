import { type AgentForms, createAgentForms } from "./agentForms";
import type { Agents } from "./agents";
import {
  type KeptRunTexts,
  keepRunTexts,
  type RunTextKind,
} from "./keptRunTexts";
import { type KeptTickets, keepTickets } from "./keptTickets";
import { createKeeper } from "./keptUnsent";
import type { NewMessage, SendResult } from "./messages";
import { createNewTickets, type NewTickets } from "./newTickets";
import { createOutbox, editKey, type Outbox, wordsOf } from "./outbox";
import { createProjectChanges, type ProjectChanges } from "./projectChanges";
import { remembered } from "./remembered";
import { createSettingsDrafts, type SettingsDrafts } from "./settingsDrafts";
import { createSkillForms, type SkillForms } from "./skillForms";
import type { Skills } from "./skills";
import { createThreadDrafts } from "./threadDrafts";
import { createTicketEdits, type TicketEdits } from "./ticketEdits";
import type { Tickets } from "./tickets";
import type { FileApi } from "./uploads";

/** A text from a form that was never sent. */
export type Typed = {
  label: string;
  edit?: string;
  text: string;
  isSaved?: () => boolean; // the answer to its form can come after the page closed
  isGone?: () => boolean; // whether its form went away
};
export type Unsaved = ReturnType<typeof createUnsaved>;
export type Own = ReturnType<Unsaved["of"]>;

/**
 * Keeps what each person wrote but didn't send, also after someone else signed in to the same
 * browser. It only gives it to its writer. It lives in this tab's memory, so closing the tab ends
 * it. While the writer is signed in, messages, tickets, skill drafts
 * and texts about runs are also in the browser's storage for this one tab, see keptUnsent.ts.
 */
export function createUnsaved() {
  const people = new Map<string, ReturnType<typeof createOwn>>();
  return {
    of(accountId: string) {
      const own = people.get(accountId) ?? createOwn(accountId);
      people.set(accountId, own);
      return own;
    },
    /** For someone who chose to sign out. */
    forget(accountId: string) {
      people.get(accountId)?.end();
      people.delete(accountId);
      remembered.signedOut(accountId);
    },
    /** Whether closing the tab loses nothing that anyone wrote. */
    isEmpty: () => [...people.values()].every((own) => own.isEmpty()),
  };
}

function createOwn(accountId: string) {
  const outboxes = new Map<string, Outbox>(); // for each workspace
  const tickets = new Map<string, NewTickets>(); // the same
  const ticketEdits = new Map<string, TicketEdits>(); // the same
  const runs = new Map<string, KeptRunTexts>(); // the same
  const runTexts = () => [...runs.values()].flatMap((one) => one.texts());
  const settings = new Map<string, SettingsDrafts>();
  const projects = new Map<string, ProjectChanges>(); // the same
  const agents = new Map<string, AgentForms>(); // the same
  const skills = new Map<string, SkillForms>(); // the same
  let typed: readonly Typed[] = [];
  let here = false;
  let stopWatching: (() => void) | undefined;
  let isLost = (_workspaceId: string) => false; // whether they left it, or were removed
  let typedNow = (): readonly Typed[] => []; // in the forms of the page that is open

  const kept = new Map<string, KeptTickets>();
  function keptFor(workspaceId: string) {
    const known = kept.get(workspaceId);
    if (known) return known;
    const drafts: KeptTickets = keepTickets(
      { accountId, workspaceId },
      () => here && !isLost(workspaceId) && kept.get(workspaceId) === drafts,
    );
    kept.set(workspaceId, drafts);
    return drafts;
  }

  /** For texts that no other place here has already. */
  function keep(fields: readonly Typed[]) {
    const drafts = [...outboxes.values()]
      .flatMap((one) => one.drafts().map((draft) => draft.text))
      .concat(runTexts())
      .concat([...tickets.values()].flatMap((one) => one.drafts()))
      .concat([...agents.values()].flatMap((one) => one.texts()))
      .concat([...skills.values()].flatMap((one) => one.texts()))
      .concat([...ticketEdits.values()].flatMap((one) => one.drafts()));
    // An open edit now stands with the other texts to copy on return.
    const captured = fields.filter((one) => !drafts.includes(one.text));
    const edits = new Set(
      captured.flatMap((one) => (one.edit ? [one.edit] : [])),
    );
    if (edits.size)
      for (const outbox of outboxes.values())
        outbox.clearEdits((one) =>
          edits.has(editKey(one.place, one.original.id)),
        );
    typed = typed.concat(captured);
  }

  // Storage can be full or blocked. Check the actual copy before offering a reload.
  function stored(workspaceId: string, box: Outbox) {
    const saved = createKeeper({ accountId, workspaceId }, () => false).read();
    return box
      .drafts()
      .every(({ place, text }) =>
        saved.drafts.some(
          (draft) =>
            draft.place.channelId === place.channelId &&
            draft.place.threadId === place.threadId &&
            draft.text === text,
        ),
      );
  }

  const nothingLeft = (allowStoredDrafts: boolean) =>
    typedNow().length === 0 &&
    typed.every((one) => one.isSaved?.()) &&
    [...settings.values()].every((one) => one.isEmpty()) &&
    [...projects.values()].every((one) => one.isEmpty()) &&
    runTexts().every((text) => !text.trim()) &&
    [...ticketEdits.values()].every((one) => one.isEmpty()) &&
    [...tickets.values()].every((one) => one.drafts().length === 0) &&
    [...agents.values()].every((one) => one.texts().length === 0) &&
    [...skills.values()].every((one) => one.isEmpty()) &&
    [...outboxes].every(
      ([workspaceId, one]) =>
        one.edits().length === 0 &&
        one.entries().every((entry) => entry.sent) &&
        (one.drafts().every((draft) => !wordsOf(draft).trim()) ||
          (allowStoredDrafts && here && stored(workspaceId, one))),
    );

  return {
    /** While the person's pages are open, their messages may leave. */
    arrive(typedOnPage = typedNow) {
      stopWatching?.();
      stopWatching = remembered.watch(accountId);
      here = true;
      typedNow = typedOnPage;
      for (const drafts of kept.values()) drafts.save();
      for (const texts of runs.values()) texts.save();
      for (const forms of skills.values()) forms.keep();
      for (const outbox of outboxes.values()) {
        outbox.save();
        outbox.wake();
      }
    },
    isHere: () => here,
    /** For the workspaces that the person still has. Of the others, nothing is stored any more. */
    storeOnly(open: ReadonlySet<string>, owners = open) {
      isLost = (workspaceId) => !open.has(workspaceId);
      for (const [id, outbox] of outboxes) {
        if (open.has(id)) continue;
        outboxes.delete(id);
        outbox.clearEdits(() => true);
        outbox.uploads?.clear(() => true);
        for (const entry of outbox.entries())
          outbox.uploads?.forget(entry.files ?? []);
      }
      for (const id of settings.keys())
        if (!owners.has(id)) settings.delete(id);
      for (const id of projects.keys()) if (isLost(id)) projects.delete(id);
      for (const id of agents.keys()) if (isLost(id)) agents.delete(id);
      for (const id of skills.keys()) if (isLost(id)) skills.delete(id);
      for (const id of runs.keys()) if (isLost(id)) runs.delete(id);
      for (const id of kept.keys()) {
        if (open.has(id)) continue;
        kept.delete(id);
        tickets.delete(id);
        ticketEdits.delete(id);
      }
    },
    /**
     * For a part of the page that breaks while the rest stays. Call it before the part goes away,
     * and the result after that. It keeps what was typed in forms that are gone.
     */
    beforeBreak() {
      const before = typedNow();
      return () => keep(before.filter((one) => one.isGone?.()));
    },
    /** Takes along what the forms on the page still held. */
    leave(fields: readonly Typed[]) {
      stopWatching?.();
      here = false;
      for (const { uploads } of outboxes.values()) uploads?.stop();
      typedNow = () => [];
      keep(fields);
    },
    /** Nothing goes up any more, and nothing waits. */
    end() {
      stopWatching?.();
      here = false;
      for (const { uploads } of outboxes.values()) uploads?.clear(() => true);
    },
    outbox(
      workspaceId: string,
      send: (message: NewMessage) => Promise<SendResult>,
      files?: FileApi,
    ) {
      const known = outboxes.get(workspaceId);
      if (known) return known;
      // A late answer or retry must not revive an old outbox after a new invitation.
      const active = (): boolean =>
        here && outboxes.get(workspaceId) === outbox;
      const keeper = createKeeper({ accountId, workspaceId }, active);
      const outbox: Outbox = createOutbox(send, active, files, keeper);
      outboxes.set(workspaceId, outbox);
      queueMicrotask(outbox.wake); // what was left before a reload
      return outbox;
    },
    /** What they write about one run, see keptRunTexts.ts. */
    runTexts(workspaceId: string, runId: string, kind: RunTextKind) {
      const known = runs.get(workspaceId);
      if (known) return known.of(runId, kind);
      const texts: KeptRunTexts = keepRunTexts(
        { accountId, workspaceId },
        () => here && !isLost(workspaceId) && runs.get(workspaceId) === texts,
      );
      runs.set(workspaceId, texts);
      return texts.of(runId, kind);
    },
    /** The forms for new tickets, with what was typed in them. */
    newTickets(workspaceId: string, create: Tickets["create"]) {
      const known = tickets.get(workspaceId);
      if (known) return known;
      const forms = createNewTickets(create, keptFor(workspaceId));
      tickets.set(workspaceId, forms);
      // After the person left, only the answer to a save still changes a form.
      forms.subscribe(() => {
        if (!here) tellLateSave();
      });
      return forms;
    },
    /** The unsaved texts of tickets that exist. */
    ticketEdits(workspaceId: string, change: Tickets["change"]) {
      const known = ticketEdits.get(workspaceId);
      if (known) return known;
      const edits = createTicketEdits(change, keptFor(workspaceId));
      ticketEdits.set(workspaceId, edits);
      edits.subscribe(() => {
        if (!here) tellLateSave();
      });
      return edits;
    },
    threadDrafts(
      workspaceId: string,
      ask: Parameters<typeof createThreadDrafts>[0],
    ) {
      return createThreadDrafts(ask, keptFor(workspaceId));
    },
    settings(workspaceId: string) {
      const forms = settings.get(workspaceId) ?? createSettingsDrafts();
      settings.set(workspaceId, forms);
      return forms;
    },
    /** What they typed for projects that exist. */
    projectChanges(workspaceId: string) {
      const changes = projects.get(workspaceId) ?? createProjectChanges();
      projects.set(workspaceId, changes);
      return changes;
    },
    /** The forms about agents, with what was typed in them. */
    agentForms(workspaceId: string, api: Pick<Agents, "create" | "change">) {
      const forms =
        agents.get(workspaceId) ?? createAgentForms(api, tellLateSave);
      agents.set(workspaceId, forms);
      return forms;
    },
    /** The forms about skills, with what was typed in them. */
    skillForms(workspaceId: string, api: Pick<Skills, "create" | "edit">) {
      const known = skills.get(workspaceId);
      if (known) return known;
      const forms: SkillForms = createSkillForms(api, tellLateSave, {
        owner: { accountId, workspaceId },
        active: () =>
          here && !isLost(workspaceId) && skills.get(workspaceId) === forms,
      });
      skills.set(workspaceId, forms);
      return forms;
    },
    typed: () => typed.filter((one) => !one.isSaved?.()),
    discardTyped() {
      typed = [];
    },
    isEmpty: () => nothingLeft(false),
    canReload: () => nothingLeft(true),
  };
}

type Field = Pick<
  HTMLInputElement,
  "isConnected" | "type" | "value" | "defaultValue"
> & { dataset?: { edit?: string } };

/** The texts that someone typed in these fields and that aren't saved. Never a password. */
export function typedIn<T extends Field>(
  fields: Iterable<T>,
  labelOf: (field: T) => string,
): Typed[] {
  return [...fields]
    .filter((field) => ["text", "textarea", "email"].includes(field.type))
    .filter((field) => field.isConnected && field.value.trim() !== "")
    .filter((field) => field.value !== field.defaultValue)
    .map((field) => ({
      label: labelOf(field),
      edit: field.dataset?.edit,
      text: field.value,
      isSaved: () => field.value === field.defaultValue,
      isGone: () => !field.isConnected,
    }));
}

const lateSaves = new Set<() => void>();

/** Calls the listener when a form was saved after it had left the page. The result ends that. */
export function onLateSave(listener: () => void) {
  lateSaves.add(listener);
  return () => {
    lateSaves.delete(listener);
  };
}

function tellLateSave() {
  for (const listener of lateSaves) listener();
}

/** Says that these fields are saved, if they still have what was sent. */
export function markSaved(
  fields: Iterable<Pick<HTMLInputElement, "name" | "value" | "defaultValue">>,
  sent: FormData,
) {
  for (const field of fields)
    if (sent.get(field.name) === field.value) field.defaultValue = field.value;
  tellLateSave();
}
