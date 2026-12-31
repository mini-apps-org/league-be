-- Development seed, not part of the schema. Apply with psql after the schema is in place.
--
-- Matches the schema after 20261231-1-add-schedules-for-divisions.sql: a division has a
-- schedule, and its matches are drafts, byes or scheduled.
--
-- Re-runnable: it first empties the league data it owns, so applying it again resets the
-- development data rather than failing on duplicates. It never touches roles, permissions,
-- roles_permissions or race_chart (filled by 000001-init.sql), nor any real account — only
-- the two dev-… users it creates itself.
--
-- Natural keys (league name, session name, team code, player full name) are used for every
-- lookup so the file never depends on generated uuids and can be re-read top to bottom. Full
-- names are unique within this seed only; the schema does not require it.
--
-- Players get no member id: member_id defaults to '' and is assigned by hand.

BEGIN;

-- CASCADE also empties the tables that reference these (individual_matches, players_stats,
-- skill_level_history, league_operators); all of it is league data. RESTART IDENTITY
-- resets skill_level_history's id.
TRUNCATE TABLE
	leagues,
	league_sessions,
	divisions,
	venues,
	teams,
	players,
	team_rosters,
	team_matches,
	division_schedules,
	schedule_weeks,
	session_no_play_dates,
	division_no_play_dates,
	schedule_changes
RESTART IDENTITY CASCADE;

-- The seed's own accounts only. No foreign key cascades, so their roles and sessions go
-- first; the TRUNCATE above already emptied every other table that references them.
WITH dev_users AS (
	SELECT id FROM users WHERE google_sub IN ('dev-admin-google-sub', 'dev-captain-google-sub')
), removed_users_roles AS (
	DELETE FROM users_roles WHERE user_id IN (SELECT id FROM dev_users)
), removed_users_sessions AS (
	DELETE FROM users_sessions WHERE user_id IN (SELECT id FROM dev_users)
)
DELETE FROM users WHERE id IN (SELECT id FROM dev_users);


INSERT INTO leagues (name, description, location, contact_email, timezone)
VALUES ('MVIP League', 'Development league', 'Ho Chi Minh City', 'ops@mvip-league.com', 'Asia/Ho_Chi_Minh');

-- Every type and status, so the session list's filters and sorts have something to show. Only
-- Spring 2027 is active (league_sessions_one_active_per_league) and has divisions and matches.
INSERT INTO league_sessions (league_id, name, session_type, session_year, starts_on, ends_on, status, is_active)
SELECT l.id, s.name, s.session_type, s.session_year, s.starts_on, s.ends_on, s.status, s.is_active
FROM leagues l
CROSS JOIN (VALUES
	('Fall 2025',   'FALL',   2025, DATE '2025-09-08', DATE '2025-12-14', 'COMPLETE',    false),
	('Spring 2026', 'SPRING', 2026, DATE '2026-01-12', DATE '2026-04-26', 'COMPLETE',    false),
	('Summer 2026', 'SUMMER', 2026, DATE '2026-05-11', DATE '2026-08-09', 'CANCELLED',   false),
	('Fall 2026',   'FALL',   2026, DATE '2026-09-01', DATE '2026-12-20', 'COMPLETE',    false),
	('Spring 2027', 'SPRING', 2027, DATE '2027-01-11', DATE '2027-04-25', 'IN_PROGRESS', true),
	('Summer 2027', 'SUMMER', 2027, DATE '2027-05-10', DATE '2027-08-15', 'DRAFT',       false)
) AS s (name, session_type, session_year, starts_on, ends_on, status, is_active)
WHERE l.name = 'MVIP League';

-- 8-Ball Open is published, 9-Ball Open is a draft with blocking issues, 8-Ball Thursday is
-- published with 5 teams, so one has a bye each week, and 10-Ball Friday is not scheduled.
INSERT INTO divisions (session_id, name, format, skill_level_cap, play_day, start_time, bye_points)
SELECT s.id, d.name, d.format, 23, d.play_day, d.start_time, d.bye_points
FROM league_sessions s
CROSS JOIN (VALUES
	('8-Ball Open',     '8-ball',  2, TIME '19:30', 8),
	('9-Ball Open',     '9-ball',  3, TIME '19:30', 60),
	('8-Ball Thursday', '8-ball',  4, TIME '20:00', 8),
	('10-Ball Friday',  '10-ball', 5, TIME '19:30', NULL)
) AS d (name, format, play_day, start_time, bye_points)
WHERE s.name = 'Spring 2027';

INSERT INTO venues (league_id, name, address, matches_per_night)
SELECT l.id, v.name, v.address, v.matches_per_night
FROM leagues l
CROSS JOIN (VALUES
	('Saigon Cue Club', '12 Nguyen Hue, District 1, Ho Chi Minh City', NULL),
	('The Rack Room',   '45 Le Loi, District 1, Ho Chi Minh City',     1)
) AS v (name, address, matches_per_night)
WHERE l.name = 'MVIP League';

-- Each team belongs to one division (teams.division_id), as POST /teams creates it. 03304 has
-- no venue, so its home matches in the draft are blocking issues.
INSERT INTO teams (division_id, venue_id, team_code, name)
SELECT d.id, v.id, t.team_code, t.name
FROM (VALUES
	('8-Ball Open',     '03209', 'Corner Pocket Crew', 'Saigon Cue Club'),
	('8-Ball Open',     '03214', 'Eight Ball Bandits', 'Saigon Cue Club'),
	('8-Ball Open',     '03211', 'Rack Attack',        'Saigon Cue Club'),
	('8-Ball Open',     '03207', 'Side Pocket Social', 'Saigon Cue Club'),
	('9-Ball Open',     '03301', 'Nine on the Snap',   'The Rack Room'),
	('9-Ball Open',     '03302', 'Golden Break',       'The Rack Room'),
	('9-Ball Open',     '03303', 'Push Out',           'The Rack Room'),
	('9-Ball Open',     '03304', 'Combo Kings',        NULL),
	('8-Ball Thursday', '03401', 'Chalk It Up',        'Saigon Cue Club'),
	('8-Ball Thursday', '03402', 'Bank Shot',          'Saigon Cue Club'),
	('8-Ball Thursday', '03403', 'Scratch That',       'Saigon Cue Club'),
	('8-Ball Thursday', '03404', 'Cue Tips',           'Saigon Cue Club'),
	('8-Ball Thursday', '03405', 'Long Rail',          'Saigon Cue Club')
) AS t (division_name, team_code, name, venue_name)
JOIN divisions d   ON d.name = t.division_name
LEFT JOIN venues v ON v.name = t.venue_name;


-- Skill levels are deliberately top-heavy on 03209 and 03211: their five strongest total
-- 29 and 27, so the 23-Rule actually binds and phase 6's "Would break 23" state is
-- reachable. A roster of all 4s would never trigger it and would ship untested.
CREATE TEMP TABLE seed_players (
	full_name   TEXT,
	skill_level SMALLINT,
	is_paid     BOOLEAN,
	team_code TEXT,
	is_captain  BOOLEAN
) ON COMMIT DROP;

INSERT INTO seed_players VALUES
	-- 03209 Corner Pocket Crew — top five = 7+6+6+5+5 = 29
	('Le Minh Quan',     7, true,  '03209', true),
	('Tran Hoang Nam',   6, true,  '03209', false),
	('Nguyen Thi Mai',   6, true,  '03209', false),
	('Pham Van Dung',    5, true,  '03209', false),
	('Vo Thanh Tung',    5, true,  '03209', false),
	('Dang Kim Anh',     4, true,  '03209', false),
	('Bui Quoc Huy',     3, true,  '03209', false),
	('Ho Ngoc Lan',      2, false, '03209', false),

	-- 03214 Eight Ball Bandits — top five = 6+5+5+4+4 = 24, binds by one
	('Nguyen Van Tuan',  6, true,  '03214', true),
	('Le Thi Hong',      5, true,  '03214', false),
	('Tran Dinh Phuc',   5, true,  '03214', false),
	('Pham Thi Thuy',    4, true,  '03214', false),
	('Do Van Khanh',     4, true,  '03214', false),
	('Ngo Minh Chau',    3, true,  '03214', false),
	('Huynh Gia Bao',    3, true,  '03214', false),

	-- 03211 Rack Attack — top five = 7+7+6+4+3 = 27
	('Vu Dinh Long',     7, true,  '03211', true),
	('Truong My Linh',   7, true,  '03211', false),
	('Phan Van Loc',     6, true,  '03211', false),
	('Dinh Thi Nga',     4, true,  '03211', false),
	('Luong Hai Son',    3, true,  '03211', false),
	('Cao Thi Yen',      3, true,  '03211', false),
	('Ly Thanh Dat',     2, true,  '03211', false),
	('Mai Van Thinh',    2, false, '03211', false),

	-- 03207 Side Pocket Social — top five = 5+5+4+4+4 = 22, never binds
	('Trinh Quoc Vinh',  5, true,  '03207', true),
	('Nguyen Thu Ha',    5, true,  '03207', false),
	('Hoang Van Tam',    4, true,  '03207', false),
	('Chu Thi Diem',     4, true,  '03207', false),
	('Ta Minh Duc',      4, true,  '03207', false),
	('Kieu Van Sang',    3, true,  '03207', false),
	('Lam Thi Oanh',     2, true,  '03207', false);

INSERT INTO players (full_name, skill_level, is_paid)
SELECT full_name, skill_level, is_paid FROM seed_players;

INSERT INTO team_rosters (division_id, team_id, player_id)
SELECT d.id, t.id, p.id
FROM seed_players sp
JOIN teams t   ON t.team_code = sp.team_code
JOIN players p ON p.full_name = sp.full_name
JOIN divisions d ON d.name = '8-Ball Open';

-- The dev captain also plays on Thursday, so a player with two teams, one on a bye, can be seen.
INSERT INTO team_rosters (division_id, team_id, player_id)
SELECT t.division_id, t.id, p.id
FROM teams t
JOIN players p ON p.full_name = 'Le Minh Quan'
WHERE t.team_code = '03401';

UPDATE teams t
SET captain_player_id = p.id
FROM seed_players sp
JOIN players p ON p.full_name = sp.full_name
WHERE sp.is_captain AND t.team_code = sp.team_code;


-- Tết: two nights of each division's play day.
INSERT INTO session_no_play_dates (session_id, play_date, reason)
SELECT s.id, n.play_date, 'Tết'
FROM league_sessions s
CROSS JOIN (VALUES
	(DATE '2027-02-02'), (DATE '2027-02-03'), (DATE '2027-02-04'), (DATE '2027-02-05'),
	(DATE '2027-02-09'), (DATE '2027-02-10'), (DATE '2027-02-11'), (DATE '2027-02-12')
) AS n (play_date)
WHERE s.name = 'Spring 2027';

INSERT INTO division_schedules (division_id, status, first_play_date, night_count, play_day, start_time, seed, published_at)
SELECT d.id, x.status, x.first_play_date, x.night_count, d.play_day, d.start_time, 1,
       CASE WHEN x.status = 'PUBLISHED' THEN now() END
FROM (VALUES
	('8-Ball Open',     'PUBLISHED', DATE '2027-01-12', 6),
	('9-Ball Open',     'DRAFT',     DATE '2027-01-13', 3),
	('8-Ball Thursday', 'PUBLISHED', DATE '2027-01-14', 5)
) AS x (division_name, status, first_play_date, night_count)
JOIN divisions d ON d.name = x.division_name;

INSERT INTO schedule_weeks (division_id, kind, week_no, play_date, reason)
SELECT d.id, CASE WHEN w.week_no IS NULL THEN 'NO_PLAY' ELSE 'REGULAR' END, w.week_no, w.play_date,
       CASE WHEN w.week_no IS NULL THEN 'Tết' END
FROM (VALUES
	('8-Ball Open',     1,    DATE '2027-01-12'),
	('8-Ball Open',     2,    DATE '2027-01-19'),
	('8-Ball Open',     3,    DATE '2027-01-26'),
	('8-Ball Open',     NULL, DATE '2027-02-02'),
	('8-Ball Open',     NULL, DATE '2027-02-09'),
	('8-Ball Open',     4,    DATE '2027-02-16'),
	('8-Ball Open',     5,    DATE '2027-02-23'),
	('8-Ball Open',     6,    DATE '2027-03-02'),
	('9-Ball Open',     1,    DATE '2027-01-13'),
	('9-Ball Open',     2,    DATE '2027-01-20'),
	('9-Ball Open',     3,    DATE '2027-01-27'),
	('8-Ball Thursday', 1,    DATE '2027-01-14'),
	('8-Ball Thursday', 2,    DATE '2027-01-21'),
	('8-Ball Thursday', 3,    DATE '2027-01-28'),
	('8-Ball Thursday', NULL, DATE '2027-02-04'),
	('8-Ball Thursday', NULL, DATE '2027-02-11'),
	('8-Ball Thursday', 4,    DATE '2027-02-18'),
	('8-Ball Thursday', 5,    DATE '2027-02-25')
) AS w (division_name, week_no, play_date)
JOIN divisions d ON d.name = w.division_name;

-- Each match is on its week's night at the home team's venue; no away team is a bye.
INSERT INTO team_matches (division_id, status, week_no, home_team_id, away_team_id, venue_id, scheduled_at, original_scheduled_at)
SELECT h.division_id,
       CASE WHEN ds.status = 'DRAFT' THEN 'DRAFT' WHEN a.id IS NULL THEN 'BYE' ELSE 'SCHEDULED' END,
       f.week_no, h.id, a.id,
       CASE WHEN a.id IS NOT NULL THEN h.venue_id END,
       night.starts_at,
       CASE WHEN ds.status = 'PUBLISHED' AND a.id IS NOT NULL THEN night.starts_at END
FROM (VALUES
	(1, '03209', '03214'), (1, '03211', '03207'),
	(2, '03211', '03209'), (2, '03207', '03214'),
	(3, '03209', '03207'), (3, '03214', '03211'),
	(4, '03207', '03209'), (4, '03211', '03214'),
	(5, '03214', '03209'), (5, '03207', '03211'),
	(6, '03209', '03211'), (6, '03214', '03207'),

	(1, '03301', '03302'), (1, '03303', '03304'),
	(2, '03303', '03301'), (2, '03304', '03302'),
	(3, '03301', '03304'), (3, '03302', '03303'),

	(1, '03402', '03405'), (1, '03403', '03404'), (1, '03401', NULL),
	(2, '03403', '03401'), (2, '03404', '03405'), (2, '03402', NULL),
	(3, '03404', '03402'), (3, '03405', '03401'), (3, '03403', NULL),
	(4, '03405', '03403'), (4, '03401', '03402'), (4, '03404', NULL),
	(5, '03401', '03404'), (5, '03402', '03403'), (5, '03405', NULL)
) AS f (week_no, home, away)
JOIN teams h                ON h.team_code = f.home
LEFT JOIN teams a           ON a.team_code = f.away
JOIN division_schedules ds  ON ds.division_id = h.division_id
JOIN schedule_weeks w       ON w.division_id = h.division_id AND w.week_no = f.week_no
CROSS JOIN LATERAL (SELECT (w.play_date + ds.start_time) AT TIME ZONE 'Asia/Ho_Chi_Minh' AS starts_at) AS night;


-- Dev identities. These can never actually sign in: nobody holds these google_sub values and
-- there is no password anywhere in this system, so they exist only to give the role checks and
-- the captain-owns-this-night rule something to resolve against before a real Google login.
INSERT INTO users (google_sub, email, email_verified, name)
VALUES
	('dev-admin-google-sub',   'admin@example.test',   true, 'Dev Admin'),
	('dev-captain-google-sub', 'captain@example.test', true, 'Dev Captain');

INSERT INTO users_roles (user_id, role_id)
SELECT u.id, r.id
FROM users u
JOIN roles r ON (u.google_sub, r.code) IN (
	('dev-admin-google-sub',   'SUPER_ADMIN'),
	('dev-captain-google-sub', 'CAPTAIN')
);

-- The dev captain is the captain of 03209, so their first night is 03209 v 03214.
UPDATE players p
SET user_id = u.id
FROM users u
WHERE u.google_sub = 'dev-captain-google-sub' AND p.full_name = 'Le Minh Quan';


COMMIT;
