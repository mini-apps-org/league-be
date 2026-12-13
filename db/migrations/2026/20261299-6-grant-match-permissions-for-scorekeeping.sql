-- Scorekeeping uses the existing MATCH feature (config.PermissionFeatureMatches) rather than
-- a new one: first put-up, scorekeeper, take-over, draft backup and team submissions are all
-- part of playing a team match. The four match codes keep their meaning; their descriptions
-- now name the scorekeeping actions too.
--
-- Any player on a team may keep score or take over, so PLAYER gains match.create and
-- match.update (CAPTAIN already holds both, and both roles hold match.read). "Only my own
-- team", and "only an admin schedules or edits a team match", are service rules, not codes.
--
-- Re-runnable: the UPDATEs set the same values again, and the INSERT ends in
-- ON CONFLICT DO NOTHING.

BEGIN;

UPDATE permissions SET description = 'See team matches, their put-up order, scorekeeper, team submissions and results.'
WHERE code = 'match.read';

UPDATE permissions SET description = 'Schedule a team match; claim scoring for a team and request a take-over.'
WHERE code = 'match.create';

UPDATE permissions SET description = 'Put players up, set the first put-up, answer or cancel a take-over, save the draft and submit the team scorecard.'
WHERE code = 'match.update';

UPDATE permissions SET description = 'Remove a scheduled match, or clear a first put-up saved by mistake.'
WHERE code = 'match.delete';

INSERT INTO roles_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (r.code, p.code) IN (
	('PLAYER', 'match.create'),
	('PLAYER', 'match.update')
)
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMIT;
