// Evidence-only entry: mount the settings-models harness so the permission
// face and the fact rows can be screenshotted in the web host. Committed so
// the evidence command in openspec/changes/keel-models-390/tasks.md is
// reproducible; never part of the shipped app and not a discovered test (the
// runner only picks `*.test.ts`/`*.test.tsx`).
import "./src/screens/settings-models.harness";
