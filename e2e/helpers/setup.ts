import type { JsonObject } from "@bufbuild/protobuf";
import { type Run, RunKind, RunState } from "../gen/run/v1/run_pb";
import { adminRunClient, datasourceClient } from "./api";
import { closeRedis, deleteSession, seedSession } from "./auth";
import { vcrURL } from "./config";
import { utcDay } from "./day";
import {
  closeDB,
  deleteUsers,
  seedDatasource,
  seedDescribedInstr,
  seedUser,
  setCorpActSource,
  setIdentifierEventSource,
} from "./db";

// Each datasource is the proxy under the provider's hostname. The credential
// is a placeholder that the proxy strips before anything leaves the stack.
// With a credential, the service calls OpenFIGI at its authenticated rate.
// Massive's paid plans have no rate limit, and EODHD allows 250 identifiers
// a minute. The suite's fetches are therefore not spaced by seconds. Each
// plan named here serves the whole history of its product, so the first day
// of that history does not follow the clock. The recordings of prices come
// from keys that serve one or two years, so a replayed answer covers the
// earlier days of a plan's history without a price. The proxy moves those
// years with the clock, so a relative spec reads prices on days inside them.
// The google_sheets row is only seeded: an administrator uploads its prices,
// and the service does not fetch from it.
const datasources: {
  name: string;
  precedence: number;
  endpoint: string;
  config: JsonObject;
}[] = [
  {
    name: "openfigi",
    precedence: 1,
    endpoint: "http://openfigi.vcr:8080",
    config: {},
  },
  {
    name: "massive",
    precedence: 2,
    endpoint: "http://massive.vcr:8080",
    config: { stocks_plan: "advanced", currencies_plan: "starter" },
  },
  {
    name: "eodhd",
    precedence: 3,
    endpoint: "http://eodhd.vcr:8080",
    config: { plan: "all_in_one" },
  },
  {
    name: "google_sheets",
    precedence: 4,
    endpoint: "http://sheets.invalid",
    config: {},
  },
];
const credential = "e2e";

// Names the proxy as every datasource. The registry reads the table only
// when a row changes through the datasource service, so the values are
// also saved through it. Massive is the identifier event source and the
// corporate actions source of the US. It also gives the relative specs the
// days since the anchor day of the recordings. It fails when the proxy and
// the service disagree on today.
export default async function setup(): Promise<void> {
  try {
    const proxy = await anchor();
    for (const d of datasources) {
      await seedDatasource({ ...d, credential });
    }
    await setIdentifierEventSource("US", "massive");
    await setCorpActSource("US", "massive");
    await seedDescribedInstr();
    const admin = await seedUser("admin");
    const session = await seedSession(admin);
    try {
      for (const d of datasources) {
        await datasourceClient(session).updateDatasource({
          name: d.name,
          enabled: true,
          endpoint: d.endpoint,
          credential,
          config: d.config,
        });
      }
      const run = await rebuild(session);
      const today = run.startedAt ? utcDay(run.startedAt) : "";
      if (today !== proxy.today) {
        throw new Error(
          `the proxy started on ${proxy.today} and the service ran on ${today}: restart the stack`,
        );
      }
    } finally {
      await deleteSession(session);
      await deleteUsers([admin.id]);
    }
  } finally {
    await closeDB();
    await closeRedis();
  }
}

// anchor reads the day the proxy started on and the anchor day of its
// recordings, and sets E2E_RELATIVE_DAYS to the days between them. The proxy
// moves its recorded dates by days counted to the same start day.
async function anchor(): Promise<{ today: string }> {
  const resp = await fetch(`${vcrURL}/anchor`);
  if (!resp.ok) {
    throw new Error(`GET ${vcrURL}/anchor answered ${resp.status}`);
  }
  const { today, anchor } = (await resp.json()) as {
    today: string;
    anchor: string;
  };
  const ms =
    Date.parse(`${today}T00:00:00Z`) - Date.parse(`${anchor}T00:00:00Z`);
  process.env.E2E_RELATIVE_DAYS = String(Math.round(ms / 86_400_000));
  return { today };
}

// rebuild starts a rebuild ticker validity run, waits for it to complete and
// returns it. Global setup runs outside any test, so it polls without
// Playwright's expect.
async function rebuild(session: string): Promise<Run> {
  const runs = adminRunClient(session);
  const { run } = await runs.startSystemRun({
    kind: RunKind.REBUILD_TICKER_VALIDITY,
  });
  for (let i = 0; i < 60; i++) {
    const got = (await runs.getRun({ runId: run!.id })).run?.run;
    const state = got?.state;
    if (got && state === RunState.COMPLETED) {
      return got;
    }
    if (state === RunState.FAILED || state === RunState.INTERRUPTED) {
      throw new Error(`rebuild ticker validity run ${run!.id} stopped`);
    }
    await new Promise((r) => setTimeout(r, 500));
  }
  throw new Error(`rebuild ticker validity run ${run!.id} did not complete`);
}
