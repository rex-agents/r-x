import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import { getApp, setApp } from "../app/store";
import { beginLocalBuild, buildState, builds, closeBuild, newWorkspaceName, noteAskedLead, noteServerBuilds, openBuild, resetBuilds, startBuildFollower, wantsNewWorkspace } from "./building";
import type { WorkspaceDef } from "./setup";

const ws = (id: string, name: string) => ({ id, name, layout: "p", panels: {} }) as unknown as WorkspaceDef;
const since = (s: number) => new Date(Date.UTC(2026, 11, 5, 12, 0, s)).toISOString();

test("asking for a new workspace, and its name", () => {
  for (const p of ["Make me a new workspace.", "add a workspace for reviewing PRs", "Create a workspace called Review", "I want another space for ops", "design me a calm workspace for writing"]) {
    assert.ok(wantsNewWorkspace(p), p);
  }
  for (const p of ["make this workspace darker", "put the terminal under the editor", "change my workspace's theme"]) {
    assert.ok(!wantsNewWorkspace(p), p);
  }
  assert.equal(newWorkspaceName("Create a workspace called Review"), "Review");
  assert.equal(newWorkspaceName("a workspace named Ops Room with my threads"), "Ops Room");
  assert.equal(newWorkspaceName('make a "Release" workspace'), "Release");
  assert.equal(newWorkspaceName("make me a new workspace"), undefined);
});

test("the lead's build: a screen you're using goes to it, then to the workspace when it lands", () => {
  resetBuilds();
  setApp({ workspaces: [ws("a", "Code")], active: "a" });
  noteAskedLead();
  noteServerBuilds([{ name: "Review", by: "lead", since: since(0) }]);
  assert.equal(buildState().viewing, "review", "followed");
  assert.equal(builds().length, 1);
  // The workspace arrives (the poll) and the build ends with it.
  setApp({ workspaces: [ws("a", "Code"), ws("r", "Review")] });
  noteServerBuilds([]);
  assert.equal(buildState().viewing, null);
  assert.equal(getApp().active, "r", "opened the new workspace");
});

test("a build that ends with nothing made goes back; one already seen isn't followed again", () => {
  resetBuilds();
  setApp({ workspaces: [ws("a", "Code")], active: "a" });
  noteAskedLead();
  noteServerBuilds([{ name: "Ops", by: "lead", since: since(0) }]);
  closeBuild(); // Back
  noteServerBuilds([{ name: "Ops", by: "lead", since: since(0) }, { name: "Docs", by: "lead", since: since(5) }]);
  assert.equal(buildState().viewing, "docs", "only the new build is followed");
  noteServerBuilds([{ name: "Ops", by: "lead", since: since(0) }]);
  assert.equal(buildState().viewing, null);
  assert.equal(getApp().active, "a", "nothing made: the screen stays where it was");
});

test("the composer's build on this screen: shown at once, then the new workspace (by any name) opens", () => {
  resetBuilds();
  setApp({ workspaces: [ws("a", "Code")], active: "a" });
  const end = beginLocalBuild("New workspace");
  assert.equal(buildState().viewing, "new workspace");
  setApp({ workspaces: [ws("a", "Code"), ws("z", "Writing Room")] });
  assert.equal(buildState().viewing, "new workspace", "still building until the composer answers");
  end();
  assert.equal(buildState().viewing, null);
  assert.equal(getApp().active, "z", "the workspace that wasn't there before");
});

test("a workspace by the build's name opens as soon as the poll brings it", () => {
  resetBuilds();
  const stop = startBuildFollower();
  setApp({ workspaces: [ws("a", "Code")], active: "a" });
  noteServerBuilds([{ name: "Review", by: "lead", since: since(0) }]);
  openBuild("Review");
  setApp({ workspaces: [ws("a", "Code"), ws("r", "Review")] });
  assert.equal(buildState().viewing, null);
  assert.equal(getApp().active, "r");
  stop();
});
