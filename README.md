# Go Task Monitor portable pipeline checkpoint

This orphan-style metadata branch contains only a sanitized pipeline manifest.
It intentionally excludes local paths, runtime logs, model trajectories, credentials, cookies, and temporary artifacts.

Restore on another machine:

```bash
git clone --single-branch --branch pipeline-checkpoint https://github.com/chijiangmiao-source/go-0017.git checkpoint
node checkpoint/restore-portable-checkpoint.mjs ./restored-project
```

To restore directly into Go Task Monitor:

```bash
node scripts/import-pipeline-checkpoint.mjs https://github.com/chijiangmiao-source/go-0017.git
```

Job: pipeline-20260827080850-a7a181e7
Project source: main@8d690b84bc6a97b0eddd38b7eba683e752ede7b2
Bug baselines: 10
