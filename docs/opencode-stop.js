// Copy to .opencode/plugins/stop.js in the project.
import { spawnSync } from "node:child_process"

export default {
  id: "project-stop",
  async setup({ session }) {
    await session.hook("experimental.idle", async ({ sessionID }) => {
      const result = spawnSync("./leftlane", ["hook", "stop"], {
        cwd: new URL("../../", import.meta.url),
        input: JSON.stringify({ session_id: sessionID }),
        encoding: "utf8",
      })
      if (result.error) throw result.error
      const reply = result.stdout.trim() ? JSON.parse(result.stdout) : {}
      if (reply.decision === "block" && result.status === 0) {
        await session.synthetic({ sessionID, text: reply.reason })
      } else if (result.status !== 0 || reply.message) {
        console.error(reply.reason || reply.message || "leftlane hook stop failed")
      }
    })
  },
}
