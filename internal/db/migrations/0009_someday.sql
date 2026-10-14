-- Someday: a parking status for tasks nobody is going to touch soon.
--
-- A someday task is neither open nor done. It stays in the log, keeps its
-- history and comes back with `kb move <id> backlog`, but it must leave every
-- surface that answers "what is on my plate". kb count and the tab counts read
-- v_open_tasks, which only excluded tasks with a task.done event, so it now
-- reads the resolved status from v_task_latest instead.
DROP VIEW IF EXISTS v_open_tasks;
CREATE VIEW v_open_tasks AS
SELECT e.*
FROM   events e
JOIN   v_task_latest t ON t.id = e.id
WHERE  e.type = 'task.new'
  AND  t.status NOT IN ('done', 'someday');
