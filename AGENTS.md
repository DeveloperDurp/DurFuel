# Agent Instructions

## Isolated Demo Stacks

For coding and improvement runs in a worktree thread, read [development.md](docs/development.md).

- Start the thread's isolated demo stack from the worktree with:
  ```bash
  bash scripts/dev_stack_thread.sh up
  ```
- Inspect status or logs with `bash scripts/dev_stack_thread.sh status` and `bash scripts/dev_stack_thread.sh logs app|postgres|mailpit`.
- The stack registers itself in gitignored `.local/dev-stack.json` and stores state outside the worktree under `${XDG_STATE_HOME:-$HOME/.local/state}/durfuel/worktree-stacks/`.
- `t3.json` configures `runOnSettle: true` (`bash scripts/dev_stack_thread.sh settle`), which stops and deletes that thread's containers, volumes, network, and image when T3 Code settles the thread. Keep the thread unsettled while the demo is needed for review.
- Do not put secrets in `connection.json` or commit `.local/`. Generated demo credentials live in `<state_dir>/demo-login.json`.
- When reporting a running demo to the user, always format every URL (app root/dashboard/login, seeded vehicle pages, API docs, and Mailpit UI) as an actual clickable Markdown link (for example `[http://localhost:<port>/dashboard](http://localhost:<port>/dashboard)`), never as plain or backticked text. Include the access method, demo login, log command/path, and stop command, and leave the demo running unless asked to stop it.
