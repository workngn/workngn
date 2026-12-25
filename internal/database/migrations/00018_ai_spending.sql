-- +goose Up

-- What AI help may cost and did cost. All money is in whole billionths of a dollar. A price of one
-- billionth for a token is the same as a thousandth of a dollar for a million tokens.

-- The monthly limit. Everything that counts money locks this line first, so that two requests
-- never both take the last of it. A workspace gets its line when someone needs it.
CREATE TABLE ai_limits (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces (id) ON DELETE CASCADE,
    monthly      bigint NOT NULL DEFAULT 50000000000 CHECK (monthly BETWEEN 0 AND 1000000000000000) -- 50 dollars
);

-- Prices that an owner entered. They count before our own list.
CREATE TABLE ai_prices (
    service_id   uuid NOT NULL REFERENCES ai_services (id) ON DELETE CASCADE,
    model        text NOT NULL,
    input_price  bigint NOT NULL CHECK (input_price BETWEEN 0 AND 10000000), -- for one token sent
    output_price bigint NOT NULL CHECK (output_price BETWEEN 0 AND 10000000), -- for one token received
    PRIMARY KEY (service_id, model)
);

-- Every request that could cost something. It never holds the text or the answer. The service has
-- no link to ai_services, because the use stays when the service is removed.
CREATE TABLE ai_requests (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    workspace_id  uuid NOT NULL,
    user_id       uuid NOT NULL,
    month         date NOT NULL CHECK (extract(day FROM month) = 1), -- its first day, in UTC
    asked_at      timestamptz NOT NULL,
    company       text NOT NULL,
    address       text NOT NULL, -- only for a compatible service
    model         text NOT NULL,
    input_price   bigint NOT NULL, -- as it was then
    output_price  bigint NOT NULL,
    input_tokens  bigint NOT NULL DEFAULT 0,
    output_tokens bigint NOT NULL DEFAULT 0,
    cost          bigint NOT NULL CHECK (cost >= 0), -- the highest possible one, until settled
    settled       boolean NOT NULL DEFAULT false, -- whether the company said what it cost
    overcounted   boolean NOT NULL DEFAULT false, -- whether it said more than was possible. Then the highest cost stays
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);
CREATE INDEX ai_requests_month ON ai_requests (workspace_id, month);

-- Who closed the notice that 80% of the limit is used, and for which month.
CREATE TABLE ai_notices (
    workspace_id uuid NOT NULL,
    user_id      uuid NOT NULL,
    month        date NOT NULL,
    PRIMARY KEY (workspace_id, user_id),
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE ai_notices;
DROP TABLE ai_requests;
DROP TABLE ai_prices;
DROP TABLE ai_limits;
