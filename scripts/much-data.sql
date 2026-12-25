-- Fills one workspace with invented data, to see how fast everything is with a lot of it: 50 people,
-- 30 channels, 100,000 messages, 10,000 tickets and 5,000 files. It takes about two minutes and 200 MB.
--
-- Only for a database of your own. Create an account and a workspace in the page first. Then:
--
--   psql -X -v ON_ERROR_STOP=1 -v email=ana@example.com -f scripts/much-data.sql "$DATABASE_URL"
--
-- Other sizes go in front of -f, such as -v people=15 -v channels=60 -v messages=100000 -v tickets=3000
-- -v files=5000. At most 50 people, and at least 10 people, 12 channels, 20,000 messages and 1,000 tickets.
-- web/e2e/measurePages.mjs then opens every page and measures it.
--
-- All of them get the password of that account: person2@example.com and so on. The files have names but
-- no content, so opening one fails.
-- The same words and numbers come out every time, but not the same IDs.
\timing off
SET client_min_messages = warning;
\if :{?people} \else \set people 50 \endif
\if :{?channels} \else \set channels 30 \endif
\if :{?messages} \else \set messages 100000 \endif
\if :{?tickets} \else \set tickets 10000 \endif
\if :{?files} \else \set files 5000 \endif
BEGIN;
SET LOCAL session_replication_role = replica; -- doesn't look up each thread, which takes very long in a new table
SELECT setseed(0.5) \g /dev/null

CREATE TEMP TABLE place ON COMMIT DROP AS
	SELECT w.id AS workspace, u.id AS me, u.password_hash AS secret, w.last_number AS start
	FROM users AS u JOIN members AS m ON m.user_id = u.id JOIN workspaces AS w ON w.id = m.workspace_id
	WHERE u.email = :'email' ORDER BY w.created_at DESC LIMIT 1;
DO $$ BEGIN
	IF (SELECT count(*) FROM place) <> 1 THEN RAISE 'This person has no workspace'; END IF;
	IF (SELECT count(*) FROM members JOIN place ON workspace = workspace_id) > 1 THEN RAISE 'Only for a new workspace with one person'; END IF;
END $$;

-- A few words are common and most are rare, as in real texts.
CREATE TEMP TABLE words ON COMMIT DROP AS
	SELECT row_number() OVER () AS n, word FROM (
		SELECT unnest(string_to_array('the and we it to is that for on with this have not you can see be at from will page order payment login customer error button email server test build release review ticket design list slow today tomorrow monday fixed broken please thanks maybe again later before after new old first last open close start stop', ' ')) AS word
		UNION ALL SELECT a || b || c FROM unnest(ARRAY['ba','co','di','fu','ga','he','jo','ka','li','mo','ne','pa','ri','su','ta','vo']) AS a,
			unnest(ARRAY['lan','mer','nok','pit','rus','sel','tam','ver','win','zor']) AS b, unnest(ARRAY['a','en','ing','er','s','o']) AS c) AS all_words;
CREATE FUNCTION pg_temp.say(size integer, salt bigint) RETURNS text LANGUAGE sql VOLATILE AS $$
	SELECT string_agg(word, ' ' ORDER BY i) FROM (
		SELECT i, 1 + floor(power(random(), 3) * (SELECT count(*) FROM words))::integer AS n FROM generate_series(1, size + 0 * salt) AS i
	) AS picked JOIN words USING (n) $$;

-- The people.
CREATE TEMP TABLE people ON COMMIT DROP AS SELECT 1 AS n, me AS id FROM place UNION ALL SELECT n, uuidv7() FROM generate_series(2, :people) AS n;
INSERT INTO users (id, name, email, password_hash)
	SELECT id, (ARRAY['Ada','Ben','Cleo','Dan','Eva','Finn','Gia','Hugo','Ida','Jan'])[1 + n % 10] || ' ' || (ARRAY['Adler','Brook','Clay','Dale','Ember'])[1 + (n - 1) / 10],
		'person' || n || '@example.com', secret FROM people, place WHERE n > 1;
INSERT INTO members (workspace_id, user_id, role) SELECT workspace, id, 'member' FROM people, place WHERE n > 1;

-- The channels. The first is #general, and the last ones are three private ones and two conversations.
CREATE TEMP TABLE rooms ON COMMIT DROP AS
	SELECT 1 AS n, c.id FROM channels AS c JOIN place ON workspace = workspace_id AND name = 'general' UNION ALL SELECT n, uuidv7() FROM generate_series(2, :channels) AS n;
INSERT INTO channels (id, workspace_id, name, private, direct_key)
	SELECT id, workspace, CASE WHEN n < :channels - 1 THEN 'team-' || n ELSE '' END, n > :channels - 5,
		CASE WHEN n > :channels - 2 THEN (SELECT string_agg(p.id::text, ',' ORDER BY p.id) FROM people AS p WHERE p.n IN (1, :channels + 2 - r.n)) END
	FROM rooms AS r, place WHERE n > 1;
CREATE TEMP TABLE inside ON COMMIT DROP AS
	SELECT r.n AS room, r.id AS channel_id, p.n AS person, p.id AS user_id FROM rooms AS r, people AS p
	WHERE CASE WHEN r.n = 1 OR p.n = 1 THEN true WHEN r.n > :channels - 2 THEN p.n = :channels + 2 - r.n WHEN r.n > :channels - 5 THEN p.n <= 10 ELSE (p.n + r.n) % 3 = 0 END;
INSERT INTO channel_members (workspace_id, channel_id, user_id) SELECT workspace, channel_id, user_id FROM inside, place ON CONFLICT DO NOTHING;

-- The lines over a year: the messages, and between them "created APP-1" for each of the tickets.
\set lines (:messages + :tickets)
\set step (:lines / :tickets)
-- A quarter of the messages is in #general, and a third are replies. One thread has 1,000.
CREATE TEMP TABLE lines ON COMMIT DROP AS
	SELECT n, gen_random_uuid() AS id, n % :step = 0 AND n / :step <= :tickets AS notice, NULL::uuid AS thread_id,
		CASE WHEN n % :step = 0 AND n / :step <= :tickets THEN 2 + n / :step % 5 WHEN random() < 0.25 THEN 1 ELSE 1 + floor(random() * :channels)::integer END AS room,
		random() AS who, now() - interval '365 days' * (1 - n / (:lines + 1.0)) AS sent_at
	FROM generate_series(1, :lines) AS n;
CREATE INDEX ON lines (room, n);
ANALYZE lines; -- without these, Postgres may compare every line with every other, which takes hours
UPDATE lines AS l SET thread_id = first.id FROM lines AS first
	WHERE l.n % 3 = 0 AND NOT l.notice AND l.n > 3000 AND first.room = l.room AND first.n = (
		SELECT max(f.n) FROM lines AS f WHERE f.room = l.room AND f.n < l.n - l.n % 400 AND f.n % 3 <> 0 AND NOT f.notice AND f.n % 5 = 1);
UPDATE lines SET room = 1, thread_id = (SELECT id FROM lines WHERE room = 1 AND n > :lines - 10000 AND n % 3 = 1 AND NOT notice ORDER BY n LIMIT 1)
	WHERE n > :lines - 5000 AND n % 5 = 0 AND NOT notice;
CREATE TEMP TABLE projects_here ON COMMIT DROP AS SELECT n, uuidv7() AS id, (ARRAY['APP','WEB','PAY','OPS','DOC'])[n] AS prefix FROM generate_series(1, 5) AS n;
CREATE TEMP TABLE tickets_here ON COMMIT DROP AS
	SELECT l.id AS thread_id, uuidv7() AS id, l.n, l.sent_at, 1 + l.n / :step % 5 AS project, row_number() OVER (PARTITION BY l.n / :step % 5 ORDER BY l.n) AS number,
		random() AS state, 1 + floor(random() * :people)::integer AS creator, 1 + floor(random() * :people * 1.4)::integer AS assignee
	FROM lines AS l WHERE notice;

-- Most work is in two projects, so APP has more than half of the tickets.
UPDATE tickets_here SET project = 1 WHERE project IN (3, 4) OR (project = 5 AND n % 2 = 0);
UPDATE tickets_here AS t SET number = again.number FROM (SELECT id, row_number() OVER (PARTITION BY project ORDER BY n) AS number FROM tickets_here) AS again WHERE t.id = again.id;
UPDATE lines AS l SET room = 1 + t.project FROM tickets_here AS t WHERE t.thread_id = l.id;
ANALYZE lines;
CREATE INDEX ON tickets_here (thread_id);
ANALYZE tickets_here;

CREATE TEMP TABLE authors ON COMMIT DROP AS SELECT room, array_agg(user_id ORDER BY person) AS list FROM inside GROUP BY room;
INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text, sent_at, thread_id, notice, quiet)
	SELECT workspace, l.id, r.id, a.list[1 + floor(who * cardinality(a.list))::integer], start + l.n,
		CASE WHEN notice THEN (SELECT u.name || ' created ' || q.prefix || '-' || t.number FROM tickets_here AS t JOIN projects_here AS q ON q.n = t.project
				JOIN people AS p ON p.n = t.creator JOIN users AS u ON u.id = p.id WHERE t.thread_id = l.id)
			ELSE pg_temp.say(3 + (who * 37)::integer, l.n)
				|| CASE WHEN l.n % 20 = 1 THEN ' APP-' || (1 + l.n % (:tickets / 2)) ELSE '' END
				|| CASE WHEN l.n % 50 = 2 THEN ' <@person:' || (SELECT me FROM place) || '>' ELSE '' END END,
		l.sent_at, l.thread_id, notice, false
	FROM lines AS l JOIN rooms AS r ON r.n = l.room JOIN authors AS a ON a.room = l.room, place ORDER BY l.n;
ANALYZE messages;
INSERT INTO files (workspace_id, uploader_id, name, size, type, message_id, place)
	SELECT workspace, author_id, replace(pg_temp.say(1 + (number % 3)::integer, number), ' ', '_') || (ARRAY['.pdf','.csv','.docx','.zip'])[1 + number % 4], 1000 + number * 37 % 900000,
		CASE WHEN number % 4 = 0 THEN 'application/pdf' ELSE 'application/octet-stream' END, id, 0
	FROM (SELECT m.*, row_number() OVER (ORDER BY hashtext(id::text)) AS place_in FROM messages AS m JOIN place ON workspace = workspace_id WHERE NOT notice) AS sent, place
	WHERE place_in <= :files;
INSERT INTO reactions (workspace_id, message_id, emoji, user_id, number)
	SELECT workspace, l.id, (ARRAY['👍','🎉','❤️'])[1 + p.n % 3], p.id, start + l.n FROM lines AS l, people AS p, place
	WHERE l.n % 10 = 1 AND NOT l.notice AND (p.n + l.n / 10) % 17 = 0;
INSERT INTO thread_followers (workspace_id, thread_id, user_id, following)
	SELECT DISTINCT workspace, thread_id, author_id, true FROM messages JOIN place ON workspace = workspace_id WHERE thread_id IS NOT NULL ON CONFLICT DO NOTHING;
INSERT INTO read_marks (workspace_id, user_id, channel_id, thread_id, read_to)
	SELECT workspace, user_id, channel_id, NULL, start + :lines - (person * room * 37 % 20000) FROM inside, place
	ON CONFLICT ON CONSTRAINT read_marks_workspace_id_user_id_channel_id_thread_id_key DO UPDATE SET read_to = excluded.read_to;
ANALYZE thread_followers;
INSERT INTO read_marks (workspace_id, user_id, channel_id, thread_id, read_to)
	SELECT f.workspace_id, f.user_id, m.channel_id, f.thread_id, start + :lines - 5000 FROM thread_followers AS f JOIN place ON workspace = f.workspace_id
	JOIN messages AS m ON m.workspace_id = f.workspace_id AND m.id = f.thread_id ON CONFLICT DO NOTHING;

-- 5 projects with the tickets. Seven of ten are finished.
INSERT INTO projects (id, workspace_id, name, prefix, home_channel_id, last_ticket)
	SELECT q.id, workspace, 'Project ' || q.prefix, q.prefix, r.id, (SELECT coalesce(max(number), 0) FROM tickets_here WHERE project = q.n)
	FROM projects_here AS q JOIN rooms AS r ON r.n = q.n + 1, place;
INSERT INTO tickets (workspace_id, id, project_id, number, title, description, status, creator_id, thread_id, created_at, priority, assignee_id, finished_at, place)
	SELECT workspace, t.id, q.id, t.number, left(pg_temp.say(4 + t.n % 8, t.n), 200), pg_temp.say(20 + t.n % 100, t.n), s.status, c.id, t.thread_id, t.sent_at,
		(ARRAY['none','low','medium','high','urgent'])[1 + t.n % 5], p.id, CASE WHEN s.status IN ('done', 'cancelled') THEN t.sent_at + interval '3 days' END,
		-- eight letters, so that a newer one is above an older one
		(SELECT string_agg(chr(97 + (((1000000 - t.n) * 26 + 13) / (26 ^ i)::bigint % 26)::integer), '' ORDER BY i DESC) FROM generate_series(0, 7) AS i)
	FROM tickets_here AS t JOIN projects_here AS q ON q.n = t.project JOIN people AS c ON c.n = t.creator LEFT JOIN people AS p ON p.n = t.assignee
	CROSS JOIN LATERAL (SELECT CASE WHEN state < 0.1 THEN 'backlog' WHEN state < 0.2 THEN 'todo' WHEN state < 0.25 THEN 'in_progress' WHEN state < 0.3 THEN 'in_review'
		WHEN state < 0.95 THEN 'done' ELSE 'cancelled' END AS status) AS s, place;
ANALYZE tickets;
INSERT INTO ticket_changes (workspace_id, ticket_id, number, person_id, field, old_value, new_value, changed_at)
	SELECT workspace, t.id, i, c.id, 'priority', 'low', 'high', t.sent_at + i * interval '1 hour' FROM tickets_here AS t JOIN people AS c ON c.n = t.creator, generate_series(1, 4) AS i, place;
INSERT INTO labels (workspace_id, id, project_id, name, color)
	SELECT workspace, uuidv7(), q.id, 'label ' || i, (ARRAY['gray','blue','teal','olive','brown','pink','purple'])[1 + i % 7] FROM projects_here AS q, generate_series(1, 12) AS i, place;
INSERT INTO ticket_labels (workspace_id, ticket_id, label_id)
	SELECT workspace, t.id, l.id FROM tickets_here AS t JOIN projects_here AS q ON q.n = t.project JOIN labels AS l ON l.project_id = q.id, place
	WHERE (t.n + replace(l.name, 'label ', '')::integer) % 9 = 0;
INSERT INTO ticket_links (workspace_id, ticket_id, kind, other_id)
	SELECT workspace, a.id, 'blocks', b.id FROM tickets_here AS a JOIN tickets_here AS b ON b.project = a.project AND b.number = a.number + 1, place WHERE a.number % 10 = 0;

-- The inbox: every mention of the first person that is still open, 300 at most, and 100 replies for everyone else.
INSERT INTO inbox_items (workspace_id, user_id, kind, channel_id, message_id, created_at)
	SELECT workspace, me, 'mention', channel_id, m.id, sent_at FROM messages AS m, place
	WHERE workspace_id = workspace AND text LIKE '%<@person:%' AND author_id <> me ORDER BY m.number DESC LIMIT 300;
INSERT INTO inbox_items (workspace_id, user_id, kind, channel_id, message_id, created_at)
	SELECT workspace, p.id, 'reply', m.channel_id, m.id, m.sent_at FROM people AS p, place, LATERAL (
		SELECT * FROM messages WHERE workspace_id = workspace AND thread_id IS NOT NULL AND author_id <> p.id AND channel_id = (SELECT id FROM rooms WHERE n = 1) ORDER BY number DESC LIMIT 100) AS m
	WHERE p.n > 1 ON CONFLICT DO NOTHING;

INSERT INTO events (workspace_id, number, kind, channel_id, message_id, created_at)
	SELECT workspace_id, number, 'message_sent', channel_id, id, sent_at FROM messages JOIN place ON workspace = workspace_id WHERE number > start AND id IN (SELECT id FROM lines);
UPDATE workspaces SET last_number = start + :lines FROM place WHERE id = workspace;
COMMIT;
ANALYZE;
SELECT (SELECT count(*) FROM messages) AS messages, (SELECT count(*) FROM tickets) AS tickets, (SELECT count(*) FROM files) AS files, (SELECT count(*) FROM members) AS people,
	pg_size_pretty(pg_database_size(current_database())) AS size;
