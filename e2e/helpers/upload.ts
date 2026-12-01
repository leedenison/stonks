import type { JsonObject } from "@bufbuild/protobuf";
import type { Page } from "@playwright/test";
import { settled, stmtClient } from "./api";
import { sessionIn } from "./auth";
import { recording } from "./config";
import { expect } from "./test";

// uploadStmt uploads fixture from the current page and returns the id of its
// run once the run reaches state. A fixture is the path of an export, or a
// standard format statement as relStmt returns it. A statement whose run
// wrote its rows has also settled. The activity sheet stays open.
export async function uploadStmt(
  page: Page,
  fixture: string | JsonObject,
  opts: {
    state: string;
    // earlier is how many uploads the activity sheet already lists. The
    // sheet keeps listing them until it has read the new run, so the helper
    // waits for the new item before it checks the state.
    earlier?: number;
    // from narrows the start of the period the statement claims.
    from?: string;
    // rows is the count of rows the dialog must read before submitting.
    rows?: string;
    // timeout is how long the run may take to reach state, for a run that
    // waits out its retries. A recording ignores it.
    timeout?: number;
  },
): Promise<string> {
  await page.getByTestId("upload-stmt").click();
  await page.getByTestId("upload-file").setInputFiles(
    typeof fixture === "string"
      ? fixture
      : {
          name: "stmt.json",
          mimeType: "application/json",
          buffer: Buffer.from(JSON.stringify(fixture)),
        },
  );
  if (opts.rows) {
    await expect(page.getByTestId("upload-rows")).toHaveText(opts.rows);
  }
  if (opts.from) {
    await page.getByTestId("upload-from").fill(opts.from);
  }
  await page.getByTestId("upload-submit").click();
  const items = page
    .getByTestId("activity-sheet")
    .getByTestId(/^activity-item-/);
  await expect(items).toHaveCount((opts.earlier ?? 0) + 1);
  const item = items.first();
  await expect(item.getByTestId("state-chip")).toHaveAttribute(
    "data-state",
    opts.state,
    { timeout: recording ? undefined : opts.timeout },
  );
  const id = await item.getAttribute("data-testid");
  if (!id) {
    throw new Error("the activity item names no run");
  }
  const runId = id.replace("activity-item-", "");
  if (opts.state === "completed" || opts.state === "rejections") {
    await settled(stmtClient(await sessionIn(page.context())), runId);
  }
  return runId;
}
