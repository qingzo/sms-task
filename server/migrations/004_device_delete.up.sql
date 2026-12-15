-- 004: removing a phone keeps its row so task history still shows which device sent what.
ALTER TABLE devices ADD COLUMN deleted_at TIMESTAMPTZ;
