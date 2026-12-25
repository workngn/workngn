import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { failure, hasTexts, isProblem, limit } from "./replies";
import { priorityWords } from "./ticketWords";

export type AIService = components["schemas"]["AIService"];
export type AICompany = components["schemas"]["AICompany"];
export type AIModel = components["schemas"]["AIModel"];
export type AIPrice = components["schemas"]["AIPrice"];
export type AIUse = components["schemas"]["AIUse"];
export type AIUseLine = components["schemas"]["AIUseLine"];
export type AgentUse = components["schemas"]["AgentUse"];
export type AgentUseLine = components["schemas"]["AgentUseLine"];
type Models = components["schemas"]["AIModels"];
type Facts = components["schemas"]["AINotice"];
type List = components["schemas"]["AIServiceList"];
type Chosen = components["schemas"]["AIChosen"];
export type AIDraft = components["schemas"]["AIDraft"];
export type AISummary = components["schemas"]["AISummary"];
export type AIPoint = components["schemas"]["AIPoint"];
type Failure = { ok: false; message: string };
export type ServiceList = ({ ok: true } & List) | Failure;
export type ServiceAnswer = { ok: true; service: AIService } | Failure;
export type ModelsAnswer = ({ ok: true } & Models) | Failure;
/** "now" is the model as it is, if someone else changed its price in the meantime. */
export type ModelAnswer =
  { ok: true; model: AIModel } | (Failure & { now?: AIModel });
/** "now" is the limit as it is, if someone else changed it in the meantime. */
export type LimitAnswer = { ok: true } | (Failure & { now?: number });
export type UseAnswer = ({ ok: true } & AIUse) | Failure;
export type AgentUseAnswer = ({ ok: true } & AgentUse) | Failure;
export type NoticeAnswer = ({ ok: true } & Facts) | Failure;
/** What owners turn on, each by itself. */
export type AIKind = "summaries" | "drafts";
/** Without "use", this kind of help is off, and no message goes to an AI service for it. */
export type ChosenAnswer =
  | { ok: true; use?: { serviceId: string; service: string; model: string } }
  | Failure;
/** The service that gets the text. */
export type ChosenService = NonNullable<
  Extract<ChosenAnswer, { ok: true }>["use"]
>;
/** Whether people may turn AI help on in their private channels. */
export type AllowedAnswer = { ok: true; allowed: boolean } | Failure;
/** One kind of help that the workspace has, and whether it's also on in a channel. */
export type KindHere = components["schemas"]["AIKindHere"];
export type HereAnswer =
  { ok: true; allowed: boolean; kinds: KindHere[] } | Failure;
export type SummaryAnswer = { ok: true; summary: AISummary } | Failure;
export type DraftAnswer = { ok: true; draft: AIDraft } | Failure;
type Done = { ok: true } | Failure;
export type AI = ReturnType<typeof createAI>;

/** What an owner enters. The address is only for a compatible service. */
export type Entered = { address: string; key: string; paid: boolean };

type CompanyFacts = {
  id: AICompany;
  name: string;
  /** What the company does with the text, from its own documentation, checked on 2026-12-24. */
  keeps: string;
  link: string;
};

export const companies: CompanyFacts[] = [
  {
    id: "anthropic",
    name: "Anthropic",
    keeps:
      "Anthropic doesn't use the text for training without permission. It doesn't keep the text by default, but some models require 30 days.",
    link: "https://platform.claude.com/docs/en/manage-claude/api-and-data-retention",
  },
  {
    id: "openai",
    name: "OpenAI",
    keeps:
      "OpenAI doesn't use the text for training unless you agree. It usually keeps the text for up to 30 days to find misuse.",
    link: "https://developers.openai.com/api/docs/guides/your-data",
  },
  {
    id: "google",
    name: "Google",
    keeps:
      "With a free key, the text improves Google's products and people may read it. Use a key from a paid account.",
    link: "https://aistudio.google.com/docs/terms",
  },
  {
    id: "compatible",
    name: "Compatible service",
    keeps:
      "This is any service that speaks OpenAI's format, such as a model on your own computer. What happens to the text depends on who runs it.",
    link: "",
  },
];

const root = "/api/v1/workspaces/{workspaceId}/ai";
const all = `${root}/services` as const;
const one = `${all}/{serviceId}` as const;
const inPrivate = `${root}/private-channels` as const;
const inOne =
  "/api/v1/workspaces/{workspaceId}/channels/{channelId}/ai-help" as const;

/** An AI service may take 2 minutes to answer, so the page waits a little longer. */
const patience = () => ({ signal: AbortSignal.timeout(130_000) });

/** Everything the page can ask about the AI services of one workspace. Nothing here throws. */
export function createAI(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const here = { params: { path: { workspaceId } } };
  const only = (serviceId: string) => ({
    params: { path: { workspaceId, serviceId } },
  });
  const channel = (channelId: string) => ({
    params: { path: { workspaceId, channelId } },
  });
  const body = ({ address, key, paid }: Entered) =>
    address ? { address, key, paid } : { key, paid };

  const kind = (name: AIKind) => {
    const path = `${root}/${name}` as const;
    return {
      /** Which service gets the text of a thread when someone asks for this kind of help. */
      async chosen(): Promise<ChosenAnswer> {
        try {
          const { data, error } = await client.GET(path, {
            ...here,
            ...limit(),
          });
          if (data?.on === false) return { ok: true };
          return isInUse(data) ? { ok: true, use: data } : failure(error);
        } catch {
          return failure();
        }
      },
      /** Lets everyone ask for it. The server tells them in #general. */
      turnOn: (serviceId: string, model: string) =>
        done(
          client.PUT(path, {
            ...here,
            body: { serviceId, model },
            ...limit(),
          }),
        ),
      turnOff: () => done(client.DELETE(path, { ...here, ...limit() })),
    };
  };

  return {
    async list(): Promise<ServiceList> {
      try {
        const { data, error } = await client.GET(all, { ...here, ...limit() });
        const services: unknown = data?.services;
        if (data && Array.isArray(services) && services.every(isService))
          return { ok: true, secretsKey: data.secretsKey, services };
        return failure(error);
      } catch {
        return failure();
      }
    },
    connect: (company: AICompany, entered: Entered) =>
      saved(
        client.POST(all, {
          ...here,
          body: { company, ...body(entered) },
          ...limit(),
        }),
      ),
    replace: (serviceId: string, entered: Entered) =>
      saved(
        client.PUT(one, {
          ...only(serviceId),
          body: body(entered),
          ...limit(),
        }),
      ),
    remove: (serviceId: string) =>
      done(client.DELETE(one, { ...only(serviceId), ...limit() })),
    /** Asks which models the key may use. If there are none, the service's last test says why. */
    async models(serviceId: string): Promise<ModelsAnswer> {
      try {
        const { data, error } = await client.POST(`${one}/models`, {
          ...only(serviceId),
          ...patience(),
        });
        const models: unknown = data?.models;
        if (
          data &&
          Array.isArray(models) &&
          models.every(isModel) &&
          hasTexts(data, ["pricesFrom"]) &&
          isService(data.service)
        )
          return { ok: true, ...data, models };
        return failure(error);
      } catch {
        return failure();
      }
    },
    /** Asks a model one tiny question. */
    test: (serviceId: string, model: string) =>
      saved(
        client.POST(`${one}/test`, {
          ...only(serviceId),
          body: { model },
          ...patience(),
        }),
      ),
    /**
     * Says what a model costs. Without a price, the server's list counts again. "saw" is the model
     * as the page shows it. The server refuses if it has another price by now.
     */
    async setPrice(
      serviceId: string,
      saw: AIModel,
      price?: AIPrice,
    ): Promise<ModelAnswer> {
      try {
        const { data, error } = await client.PUT(`${one}/price`, {
          ...only(serviceId),
          body: { model: saw.name, price, from: { price: saw.price } },
          ...limit(),
        });
        if (isModel(data)) return { ok: true, model: data };
        const now = error && "model" in error ? error.model : undefined;
        return isModel(now) ? { ...failure(error), now } : failure(error);
      } catch {
        return failure();
      }
    },
    /** What AI help cost in a month, such as 2026-12. An empty one means now. */
    async use(month: string): Promise<UseAnswer> {
      try {
        const { data, error } = await client.GET(`${root}/use`, {
          params: { path: { workspaceId }, query: month ? { month } : {} },
          ...limit(),
        });
        return isUse(data) ? { ok: true, ...data } : failure(error);
      } catch {
        return failure();
      }
    },
    /** The same for what agents used. It's here because one page shows both. */
    async agentUse(month: string): Promise<AgentUseAnswer> {
      try {
        const { data, error } = await client.GET(
          "/api/v1/workspaces/{workspaceId}/agent-use",
          {
            params: { path: { workspaceId }, query: month ? { month } : {} },
            ...limit(),
          },
        );
        return isAgentUse(data) ? { ok: true, ...data } : failure(error);
      } catch {
        return failure();
      }
    },
    /** Changes the monthly limit, in billionths of a dollar. "from" is the one that the page shows. */
    async setLimit(monthly: number, from: number): Promise<LimitAnswer> {
      try {
        const { response, error } = await client.PUT(`${root}/limit`, {
          ...here,
          body: { monthly, from },
          ...limit(),
        });
        if (response.ok) return { ok: true };
        const now = error && "monthly" in error ? error.monthly : undefined;
        return Number.isSafeInteger(now)
          ? { ...failure(error), now }
          : failure(error);
      } catch {
        return failure();
      }
    },
    kinds: { summaries: kind("summaries"), drafts: kind("drafts") },
    async privateAllowed(): Promise<AllowedAnswer> {
      try {
        const { data, error } = await client.GET(inPrivate, {
          ...here,
          ...limit(),
        });
        return typeof data?.allowed === "boolean"
          ? { ok: true, allowed: data.allowed }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** Lets people turn AI help on in their private channels, or ends it in all of them. */
    allowPrivate: (allow: boolean) =>
      done(
        allow
          ? client.PUT(inPrivate, { ...here, ...limit() })
          : client.DELETE(inPrivate, { ...here, ...limit() }),
      ),
    /** Which help a channel has. */
    async inChannel(channelId: string): Promise<HereAnswer> {
      try {
        const { data, error } = await client.GET(inOne, {
          ...channel(channelId),
          ...limit(),
        });
        const kinds: unknown = data?.kinds;
        if (data && Array.isArray(kinds) && kinds.every(isKindHere))
          return { ok: true, allowed: data.allowed === true, kinds };
        return failure(error);
      } catch {
        return failure();
      }
    },
    /** Turns on all help in a private channel. "saw" is what the person agreed to. */
    turnOnIn: (channelId: string, saw: KindHere[]) =>
      done(
        client.PUT(inOne, {
          ...channel(channelId),
          body: {
            kinds: saw.map(({ kind, serviceId, service }) => ({
              kind,
              serviceId,
              service,
            })),
          },
          ...limit(),
        }),
      ),
    turnOffIn: (channelId: string) =>
      done(client.DELETE(inOne, { ...channel(channelId), ...limit() })),
    /** Sends a thread to the service that the person agreed to. This costs money. */
    async summarize(
      channelId: string,
      messageId: string,
      { serviceId, service }: { serviceId: string; service: string },
    ): Promise<SummaryAnswer> {
      let error: unknown;
      try {
        const answer = await client.POST(
          "/api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/summary",
          {
            params: { path: { workspaceId, channelId, messageId } },
            body: { serviceId, service },
            ...patience(),
          },
        );
        if (isSummary(answer.data)) return { ok: true, summary: answer.data };
        error = answer.error;
      } catch {
        // The words below fit this too.
      }
      return isProblem(error) ? failure(error) : lost("summary");
    },
    /** Sends what a channel shows after the message with this number. This costs money too. */
    async catchUp(
      channelId: string,
      after: number,
      { serviceId, service }: { serviceId: string; service: string },
    ): Promise<SummaryAnswer> {
      let error: unknown;
      try {
        const answer = await client.POST(
          "/api/v1/workspaces/{workspaceId}/channels/{channelId}/summary",
          {
            params: { path: { workspaceId, channelId } },
            body: { after, agreed: { serviceId, service } },
            ...patience(),
          },
        );
        if (isSummary(answer.data)) return { ok: true, summary: answer.data };
        error = answer.error;
      } catch {
        // The words below fit this too.
      }
      return isProblem(error) ? failure(error) : lost("summary");
    },
    /** Sends a thread and the project's labels to the service that the person agreed to. This costs money. */
    async draft(
      channelId: string,
      messageId: string,
      projectId: string,
      { serviceId, service }: { serviceId: string; service: string },
    ): Promise<DraftAnswer> {
      let error: unknown;
      try {
        const answer = await client.POST(
          "/api/v1/workspaces/{workspaceId}/channels/{channelId}/messages/{messageId}/draft",
          {
            params: { path: { workspaceId, channelId, messageId } },
            body: { projectId, agreed: { serviceId, service } },
            ...patience(),
          },
        );
        if (isDraft(answer.data)) return { ok: true, draft: answer.data };
        error = answer.error;
      } catch {
        // The words below fit this too.
      }
      return isProblem(error) ? failure(error) : lost("draft");
    },
    /** Whether to tell this owner that 80% of the limit is used. */
    async notice(): Promise<NoticeAnswer> {
      try {
        const { data, error } = await client.GET(`${root}/notice`, {
          ...here,
          ...limit(),
        });
        return data && hasTexts(data, ["month"])
          ? { ok: true, ...data }
          : failure(error);
      } catch {
        return failure();
      }
    },
    closeNotice: () =>
      done(client.DELETE(`${root}/notice`, { ...here, ...limit() })),
  };
}

const lost = (thing: string) => ({
  ok: false as const,
  message: `The server didn't answer, so there is no ${thing}. It may have cost money. Try again in a moment.`,
});

/** The state of a service: one word, with the kind and sign of its label. */
export function stateOf(service: AIService) {
  if (!service.keyReadable)
    return { word: "Key needed", kind: "problem", icon: "failed" } as const;
  if (!service.lastTest)
    return { word: "Not tested", kind: "plain", icon: "waiting" } as const;
  return service.lastTest.works
    ? ({ word: "Works", kind: "good", icon: "finished" } as const)
    : ({ word: "Doesn't work", kind: "problem", icon: "failed" } as const);
}

async function saved(
  request: Promise<{ data?: unknown; error?: unknown }>,
): Promise<ServiceAnswer> {
  try {
    const { data, error } = await request;
    return isService(data) ? { ok: true, service: data } : failure(error);
  } catch {
    return failure();
  }
}

/** For requests that answer nothing if they worked. */
async function done(
  request: Promise<{ response: Response; error?: unknown }>,
): Promise<Done> {
  try {
    const { response, error } = await request;
    return response.ok ? { ok: true } : failure(error);
  } catch {
    return failure();
  }
}

function hasNumbers(value: unknown, names: string[]): boolean {
  if (typeof value !== "object" || value === null) return false;
  const fields = value as Record<string, unknown>;
  return names.every((name) => Number.isSafeInteger(fields[name]));
}

function isModel(value: unknown): value is AIModel {
  if (!hasTexts(value, ["name"])) return false;
  const { price } = value as AIModel;
  return price === undefined || hasNumbers(price, ["input", "output"]);
}

function isLine(value: unknown): value is AIUseLine {
  return (
    hasTexts(value, ["name"]) &&
    hasNumbers(value, [
      "requests",
      "unsettled",
      "overcounted",
      "input",
      "output",
      "cost",
    ])
  );
}

function isUse(value: unknown): value is AIUse {
  if (!hasTexts(value, ["month"])) return false;
  const use = value as AIUse;
  return (
    Array.isArray(use.months) &&
    [use.models, use.services, use.people ?? []].every(
      (lines) => Array.isArray(lines) && lines.every(isLine),
    ) &&
    isLine(use.total)
  );
}

const isAgentLine = (value: unknown): value is AgentUseLine =>
  hasTexts(value, ["name"]) &&
  hasNumbers(value, ["runs", "unknownCost", "seconds", "cost"]);

function isAgentUse(value: unknown): value is AgentUse {
  if (!hasTexts(value, ["month"])) return false;
  const use = value as AgentUse;
  return (
    Array.isArray(use.months) &&
    [use.agents, use.tools, use.models, use.people ?? []].every(
      (lines) => Array.isArray(lines) && lines.every(isAgentLine),
    ) &&
    isAgentLine(use.total)
  );
}

function isInUse(value: unknown): value is Required<Chosen> {
  return hasTexts(value, ["serviceId", "service", "model"]);
}

function isKindHere(value: unknown): value is KindHere {
  if (!hasTexts(value, ["kind", "serviceId", "service"])) return false;
  const { kind, on } = value as KindHere;
  return (kind === "summaries" || kind === "drafts") && typeof on === "boolean";
}

function isPoint(value: unknown): value is AIPoint {
  if (!hasTexts(value, ["text"])) return false;
  const { sources } = value as AIPoint;
  return (
    Array.isArray(sources) &&
    sources.every((one) => hasTexts(one, ["messageId", "author", "sentAt"]))
  );
}

function isSummary(value: unknown): value is AISummary {
  if (!hasTexts(value, ["service", "model"])) return false;
  const { about, decided, open, messageIds } = value as AISummary;
  return (
    [about, decided, open].every(
      (points) => Array.isArray(points) && points.every(isPoint),
    ) &&
    Array.isArray(messageIds) &&
    hasNumbers(value, ["replies", "sentReplies"])
  );
}

function isDraft(value: unknown): value is AIDraft {
  return (
    hasTexts(value, ["service", "model", "title", "description"]) &&
    hasNumbers(value, ["messages", "sentMessages"]) &&
    (value as AIDraft).priority in priorityWords &&
    Array.isArray((value as AIDraft).labelIds) &&
    Array.isArray((value as AIDraft).messageIds)
  );
}

function isService(value: unknown): value is AIService {
  return hasTexts(value, ["id", "company", "name", "keyAddedBy", "keyAddedAt"]);
}
