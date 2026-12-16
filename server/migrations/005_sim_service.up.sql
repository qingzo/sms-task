-- 005: a card the phone reports as not registered on any network (e.g. "Emergency calls only") gets no tasks.
ALTER TABLE sims ADD COLUMN no_service BOOLEAN NOT NULL DEFAULT false;
