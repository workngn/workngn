import { expect } from "@playwright/test";
import { connectComputer, createAgent } from "./agentPages";
import { type Open, startTeam } from "./journey";
import type { Person } from "./person";
import type { Runner } from "./runner";
import { startProject } from "./ticketing";

// What every journey about working agents needs.

/** A team with Ana's agent Claude and a project where it may work. Her computer is offline. */
export async function agentTeam(
  open: Open,
  laptop: Runner,
  approved = true,
  bosOptions?: Parameters<typeof startTeam>[1],
) {
  const { ana, bo } = await startTeam(open, bosOptions);
  // Otherwise the page depends on whether the real one is on the computer that runs the tests.
  laptop.installClaude("pretend");
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await startProject(ana);
  if (approved) await approve(laptop);
  await laptop.close();
  return { ana, bo };
}

export const approve = async (laptop: Runner) =>
  expect(
    await laptop.command(
      "allow",
      "PAY",
      laptop.newProject("checkout", "Write a test first."),
    ),
  ).toContain("Allowed.");

/** What a person sees about the runs of the ticket. */
export const work = (person: Person) =>
  person.page.getByRole("region", { name: "Work by agents" });
