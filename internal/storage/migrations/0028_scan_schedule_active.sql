-- +goose Up
-- One active scan per schedule. The cron runner (Fire) and the console "run
-- now" action used to race on NextRunAt and each create a scan for the same
-- schedule. A partial unique index turns the second INSERT into a constraint
-- violation, which the storage layer maps to model.ErrScheduleAlreadyRunning.
--
-- Cancelling the previous run and re-running is still allowed: the index only
-- covers non-terminal statuses.
--
-- Pre-existing duplicates (the very race this index prevents) would make index
-- creation fail, so keep the newest run per schedule and cancel the rest. Those
-- are redundant executions of the same schedule; their results are superseded.
UPDATE scan
SET status = 'cancelled',
    error = CASE
        WHEN error = '' THEN 'superseded by a newer scheduled run'
        ELSE error
    END,
    finished_at = COALESCE(finished_at, created_at)
WHERE schedule_id != ''
  AND status NOT IN ('completed', 'failed', 'cancelled')
  AND id NOT IN (
      SELECT id
      FROM (
          SELECT id,
                 ROW_NUMBER() OVER (
                     PARTITION BY schedule_id
                     ORDER BY created_at DESC, seq DESC
                 ) AS rn
          FROM scan
          WHERE schedule_id != ''
            AND status NOT IN ('completed', 'failed', 'cancelled')
      )
      WHERE rn = 1
  );

CREATE UNIQUE INDEX scan_schedule_active
    ON scan(schedule_id)
    WHERE schedule_id != ''
      AND status IN ('pending', 'running', 'pausing', 'paused', 'cancelling');

-- +goose Down
DROP INDEX IF EXISTS scan_schedule_active;
