import {
  type KeyboardEvent,
  type ReactNode,
  type Ref,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import type { AI, AIUseLine, NoticeAnswer, UseAnswer } from "./ai";
import {
  Button,
  Buttons,
  Card,
  ChoiceField,
  Disclosure,
  Field,
  Note,
} from "./design";
import { followFocus } from "./focus";
import type { Live } from "./live";
import { about, dollars, tooFine, toUnits } from "./money";
import { loadProblem } from "./NotLoaded";
import { formSave } from "./SaveFeedback";
import { useAnswer } from "./useAnswer";
import { useNewMonth } from "./useCalendar";
import { useOpen } from "./useOpen";
import { useSubmit } from "./useSubmit";

const monthFormat = new Intl.DateTimeFormat(undefined, {
  month: "long",
  year: "numeric",
  timeZone: "UTC",
});

/** "December 2026" for 2026-12. */
export const monthName = (month: string) =>
  monthFormat.format(new Date(`${month}-01T00:00:00Z`));

const isProblem = (answer: UseAnswer) => !answer.ok;

type MonthFieldProps = {
  menu: Ref<HTMLSelectElement>;
  months: string[];
  month: string;
  onChosen: (month: string) => void;
};

/** Chooses one of the months that have something to see. The newest is the current one, and counts as empty. */
export function MonthField({ menu, months, month, onChosen }: MonthFieldProps) {
  const hint = "A month begins and ends at midnight in UTC.";
  if (months.length < 2) return <p className="w-quiet w-small">{hint}</p>;
  return (
    <ChoiceField
      ref={menu}
      label="Month"
      hint={hint}
      value={month}
      onChange={(event) =>
        onChosen(event.target.value === months[0] ? "" : event.target.value)
      }
    >
      {months.map((one) => (
        <option key={one} value={one}>
          {monthName(one)}
        </option>
      ))}
    </ChoiceField>
  );
}

/** The monthly limit, for owners, who should know it before they say yes to anything that costs money. */
export function useLimit(api: AI, live: Live) {
  const now = useCallback(() => api.use(""), [api]);
  const [use, , reload] = useAnswer<UseAnswer>(now, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "ai" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  return {
    limit: use?.ok ? use.limit : undefined,
    limitProblem: loadProblem("The monthly limit", use, reload),
  };
}

/** Says that nothing goes out any more this month. The notice on every page can be closed, but this stays. */
function Stopped({ api, use }: { api: AI; use: UseAnswer }) {
  const [notice, , reload] = useAnswer<NoticeAnswer>(api.notice, isNoNotice);
  // biome-ignore lint/correctness/useExhaustiveDependencies: every new answer about the use can change it
  useEffect(() => reload(), [use, reload]);
  if (!notice?.ok) return loadProblem("AI help warnings", notice, reload);
  if (!notice.stopped) return null;
  return (
    <Note>
      AI help has stopped until the next month, because what is left is too
      little for another request. To go on, raise the limit or choose a cheaper
      model.
    </Note>
  );
}
const isNoNotice = (answer: NoticeAnswer) => !answer.ok;

/** What AI help cost. The server decides what this person may see. */
export function UseSection(props: { owner: boolean; api: AI; live: Live }) {
  const [month, setMonth] = useState(""); // empty means the current one, also after midnight
  const [menu] = useState(followFocus);
  return (
    <Month
      menu={menu}
      key={month}
      {...props}
      month={month}
      onChosen={setMonth}
    />
  );
}

type Used = Extract<UseAnswer, { ok: true }>;

/** Said for both kinds of use. */
export const sameUse =
  "Each table shows the same use in another way. Amounts are rounded, so they may not add up exactly.";

type MonthProps = {
  owner: boolean;
  api: AI;
  live: Live;
  menu: Ref<HTMLSelectElement>;
  month: string;
  onChosen: (month: string) => void;
};

function Month({ owner, api, live, menu, month, onChosen }: MonthProps) {
  const ask = useCallback(() => api.use(month), [api, month]);
  const [use, , reload] = useAnswer<UseAnswer>(ask, isProblem);
  useNewMonth(reload, month);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "ai" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  const title = owner ? "Use of AI help" : "Your use of AI help";
  const leftOut = use?.ok && whyNotExact(use, owner);
  return (
    <section className="ai-group" aria-label={title}>
      <h2>{title}</h2>
      {loadProblem(title, use, reload)}
      {use?.ok && (
        <Card>
          <div className="ai-form">
            <MonthField
              menu={menu}
              months={use.months}
              month={use.month}
              onChosen={onChosen}
            />
            <p className="ai-sum">
              {monthName(use.month)}: {about(use.total.cost)}
              {use.limit !== undefined && !month && ` of ${dollars(use.limit)}`}
            </p>
            {use.limit !== undefined && !month && (
              <Stopped api={api} use={use} />
            )}
            {use.limit !== undefined && !month && (
              <Limit limit={use.limit} api={api} onSaved={reload} />
            )}
            {use.total.requests === 0 ? (
              <p className="w-quiet w-small">
                {owner ? "Nobody" : "You"} {owner ? "used" : "didn't use"} AI
                help in this month.
              </p>
            ) : (
              <>
                {leftOut && <p className="w-quiet w-small">{leftOut}</p>}
                {use.people && <Lines title="By person" lines={use.people} />}
                <Lines title="By service" lines={use.services} />
                <Lines title="By model" lines={use.models} />
              </>
            )}
            <p className="w-quiet w-small">
              These are estimates in US dollars. The AI company's bill goes to
              the owner of the key, and only that bill counts
              {owner
                ? ", so set a limit there too."
                : ". Only you and the owners see these estimates."}
            </p>
            <Disclosure name="How AI help is counted">
              <ul className="ai-notes">
                <li>A request counts in the month in which it was sent.</li>
                <li>Tests of a service count as well.</li>
                <li>Agents aren't part of this, nor of its monthly limit.</li>
                <li>{sameUse}</li>
              </ul>
            </Disclosure>
          </div>
        </Card>
      )}
    </section>
  );
}

/** Why the sums can be too high, and the tokens too low. Empty if everything is known. */
function whyNotExact({ total, services }: Used, owner: boolean): string {
  const missing = missingTokens(total);
  return [
    unsettledWords(total.unsettled),
    ...services.map((line) => overcountedWords(line, owner)),
    missing > 0 && `The tokens of ${many(missing, "request")} aren't known.`,
  ]
    .filter(Boolean)
    .join("");
}

function unsettledWords(count: number): string {
  if (count === 0) return "";
  return count === 1
    ? "1 request counts with its highest possible cost, because we don't know the real one. "
    : `${count} requests count with their highest possible cost, because we don't know the real one. `;
}

function overcountedWords(line: AIUseLine, owner: boolean): string {
  if (line.overcounted === 0) return "";
  const said =
    line.overcounted === 1
      ? `${line.name} said that 1 request used more than was possible, so it counts with its highest possible cost. `
      : `${line.name} said that ${line.overcounted} requests used more than was possible, so they count with their highest possible cost. `;
  return owner ? `${said}Check your bill there. ` : said;
}

const numbers = new Intl.NumberFormat();
export const many = (count: number, word: string) =>
  `${numbers.format(count)} ${word}${count === 1 ? "" : "s"}`;

const missingTokens = (line: AIUseLine) => line.unsettled + line.overcounted;

function requestTokens(line: AIUseLine) {
  const count = line.input + line.output;
  if (!missingTokens(line)) return many(count, "token");
  return count ? `at least ${many(count, "token")}` : "tokens not known";
}

export function UseTable({
  title,
  children,
}: {
  title: string;
  children: ReactNode;
}) {
  return (
    <div className="ai-group">
      <h3>{title}</h3>
      <table className="ai-lines" aria-label={title}>
        <thead>
          <tr>
            <th scope="col">Name</th>
            <th scope="col">Use</th>
            <th scope="col">Cost</th>
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  );
}

function Lines({ title, lines }: { title: string; lines: AIUseLine[] }) {
  return (
    <UseTable title={title}>
      {lines.map((line, index) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: two people can have the same name, and a line keeps nothing
        <tr key={index}>
          <th scope="row">
            {line.name}
            {line.service && ` at ${line.service}`}
            {line.removed && " (removed)"}
          </th>
          <td className="w-quiet w-small">
            {" "}
            {many(line.requests, "request")}, {requestTokens(line)}
          </td>
          <td>{about(line.cost)}</td>
        </tr>
      ))}
    </UseTable>
  );
}

type LimitProps = { limit: number; api: AI; onSaved: () => void };

const cent = 10_000_000; // in billionths of a dollar

/** The button that changes the monthly limit, and the form behind it. */
function Limit({ limit, api, onSaved }: LimitProps) {
  const [open, setOpen] = useState(false);
  const [late, setLate] = useState("");
  // What the person knew when they decided. The page may already show what someone else saved.
  const [seen, setSeen] = useState(limit);
  const opener = useRef<HTMLButtonElement>(null);
  function close() {
    flushSync(() => setOpen(false));
    opener.current?.focus();
  }
  return (
    <div>
      {open ? (
        <LimitForm
          limit={seen}
          send={api.setLimit}
          onChanged={(now) => {
            setSeen(now);
            onSaved();
          }}
          onCancel={close}
          onDone={() => {
            setLate("Limit saved.");
            onSaved();
            close();
          }}
          onLate={(saved) => {
            setLate(`The new limit of ${dollars(saved)} was already saved.`);
            setSeen(saved);
            onSaved();
          }}
        />
      ) : (
        <Buttons>
          <Button
            ref={opener}
            onClick={() => {
              setLate("");
              setSeen(limit);
              setOpen(true);
            }}
          >
            Change limit
          </Button>
        </Buttons>
      )}
      <p className="ai-late w-quiet w-small" aria-live="polite">
        {late}
      </p>
    </div>
  );
}

type LimitFormProps = {
  limit: number;
  send: AI["setLimit"];
  /** Someone else saved another limit, so this one was refused. */
  onChanged: (now: number) => void;
  onCancel: () => void;
  onDone: () => void;
  /** Like onDone, but this form was closed in the meantime. */
  onLate: (saved: number) => void;
};

function LimitForm(props: LimitFormProps) {
  const form = useRef<HTMLFormElement>(null);
  const open = useOpen();
  useEffect(() => form.current?.querySelector("input")?.select(), []);
  const { busy, problem, submit } = useSubmit(
    async (text) => {
      const cents = toUnits(text("limit"), 2);
      if (cents === undefined)
        return {
          ok: false as const,
          message: tooFine(text("limit"), 2)
            ? "The limit can have at most 2 digits after the point, like 12.50."
            : "Write the limit in dollars, like 50 or 12.50.",
        };
      const answer = await props.send(cents * cent, props.limit);
      if (!answer.ok && answer.now !== undefined && open.current)
        props.onChanged(answer.now);
      if (answer.ok && !open.current) props.onLate(cents * cent);
      return answer;
    },
    () => {
      if (open.current) props.onDone();
    },
  );
  const saving = formSave(busy);
  return (
    <form
      ref={form}
      className="ai-form"
      onSubmit={submit}
      onKeyDown={(event: KeyboardEvent) => {
        if (event.nativeEvent.isComposing || event.keyCode === 229) return; // picking a Japanese word
        if (event.key === "Escape") props.onCancel();
      }}
    >
      <Field
        label="Limit for each month, in dollars"
        readOnly={saving.readOnly}
        name="limit"
        inputMode="decimal"
        autoComplete="off"
        required
        defaultValue={dollars(props.limit).replace(/[$,]/g, "")}
        hint="A request that could go over the limit isn't sent. So AI help can stop a little before it. A new month starts at midnight in UTC."
      />
      <Buttons>
        <Button type="submit" aria-disabled={busy}>
          Save limit
        </Button>
        {saving.status}
        <Button onClick={props.onCancel}>Keep old limit</Button>
      </Buttons>
      {problem && <Note kind="problem">{problem}</Note>}
    </form>
  );
}
