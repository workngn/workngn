// Several tests can run at the same time, each in a worker: a process of Playwright's own.
// Every worker has its own server, page and database. scripts/e2e.sh sets the first of each.
const {
  SERVER_PORT,
  PAGE_PORT,
  E2E_DATABASE,
  TEST_PARALLEL_INDEX = "0", // from Playwright: 0 for the first worker
} = process.env;
const worker = Number(TEST_PARALLEL_INDEX);

export const serverPort = Number(SERVER_PORT) + worker;
export const pagePort = Number(PAGE_PORT) + worker;
export const pageAddress = `http://127.0.0.1:${pagePort}`;
export const databaseName = `${E2E_DATABASE}_${worker}`;
