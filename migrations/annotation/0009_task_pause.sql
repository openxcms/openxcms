-- Tasks a user set aside until a day (docs/requirements/ui.md, UI-04): the
-- task stays in its queue and keeps its due date, but moves to the end of
-- this user's list and "Next item" passes over it. The user's own working
-- state, not the court record, and seen by nobody else.
CREATE TABLE user_task_pause (
    user_id     uuid        NOT NULL,
    row_id      uuid        NOT NULL,  -- the task's filing on the primary (no foreign key across databases)
    until       date        NOT NULL,  -- the court day it comes back
    reason      text        NOT NULL DEFAULT '' CHECK (char_length(reason) <= 500),
    request_id  uuid        NOT NULL,  -- the request that set it, so a repeat changes nothing
    paused_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, row_id)
);
