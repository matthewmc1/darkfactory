# darkfactory — Agent Operating Guidelines (darkfactory)

This repository is orchestrated by **darkfactory**. Both Claude Code (`claude`) and Antigravity (`agy`) harnesses read these rules.

## Task & Scope-Lock Discipline
1. Query `darkfactory-tasks` MCP (`tasks_list_ready`) before starting autonomous work.
2. Claim a task atomically (`tasks_claim`) so file/module scope locks protect peer sessions from merge collisions.
3. Stay strictly inside your task's declared `scope_paths`. If you discover work outside scope, file a follow-up with `tasks_create_subtask` instead of editing locked peer files.
4. Keep commits clean on your isolated worktree branch; never force-push or push directly to `main`.
5. Run local build & test checks before calling `tasks_transition` to `in_review`.
