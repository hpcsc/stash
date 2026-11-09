ALTER TABLE events ADD COLUMN IF NOT EXISTS command_id UUID;
CREATE INDEX IF NOT EXISTS events_command_id ON events (command_id) WHERE command_id IS NOT NULL;