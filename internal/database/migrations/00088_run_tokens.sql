-- +goose Up

-- What the model read and wrote in one stretch of a run, as its computer counted it. All three are empty if nobody
-- knows them, as for every stretch from before. tokens_cached is the part of tokens_in that the AI service still had.
ALTER TABLE run_stretches
    ADD COLUMN tokens_in bigint,
    ADD COLUMN tokens_cached bigint,
    ADD COLUMN tokens_out bigint,
    ADD CONSTRAINT run_stretches_tokens CHECK (
        num_nulls(tokens_in, tokens_cached, tokens_out) IN (0, 3)
        AND tokens_cached >= 0 AND tokens_cached <= tokens_in AND tokens_out >= 0);

-- +goose Down
ALTER TABLE run_stretches
    DROP CONSTRAINT run_stretches_tokens, DROP COLUMN tokens_in, DROP COLUMN tokens_cached, DROP COLUMN tokens_out;
