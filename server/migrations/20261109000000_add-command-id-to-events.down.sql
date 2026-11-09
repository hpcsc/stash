DROP INDEX IF EXISTS events_command_id;
ALTER TABLE events DROP COLUMN IF EXISTS command_id;