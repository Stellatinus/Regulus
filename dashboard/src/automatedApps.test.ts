import { afterEach, describe, expect, it } from "vitest";
import { buildStoreRequest, forgetAutomatedMeta, forgetPrivateValues, initialPrivate, loadAutomatedMeta, MAX_ISSUE_URL, PRIVATE_MARK, saveAutomatedMeta, STORE_REPO, type AutomatedMeta, type MetaField } from "./automatedApps";
import { defaultName, repoAddress } from "./AutomatedApp";

const field = (over: Partial<MetaField>): MetaField => ({ id: "env.web.X", kind: "env", service: "web", key: "X", value: "v", description: "", private: false, ...over });

const meta = (fields: MetaField[]): AutomatedMeta => ({
  id: "acme",
  node: "",
  description: "A web app | with a pipe",
  source: { url: "https://github.com/acme/web", ref: "main", compose_path: "docker-compose.yml" },
  fields,
  created_at: "2026-12-07T10:00:00Z",
});

afterEach(() => window.localStorage.clear());

describe("buildStoreRequest", () => {
  const fields = [
    field({ id: "image.web", kind: "image", key: "image", value: "ghcr.io/acme/web:1" }),
    field({ id: "port.web.0", kind: "port", key: "80/tcp", value: "8080" }),
    field({ id: "volume.web.0", kind: "volume", key: "/media", value: "/srv/my-nas/media", private: true }),
    field({ id: "env.web.TOKEN", key: "TOKEN", value: "s3cr3t-value", private: true, description: "API token of my account" }),
    field({ id: "env.web.SITE", key: "SITE", value: "My site", description: "Shown in the title" }),
  ];

  it("replaces a private value by the mark, in the table and in the JSON, and keeps the rest", () => {
    const r = buildStoreRequest(meta(fields));
    expect(r.title).toBe("[Store request] acme");
    expect(r.body).not.toContain("s3cr3t-value");
    expect(r.body).not.toContain("/srv/my-nas");
    expect(r.body).toContain(PRIVATE_MARK);
    expect(r.body).toContain("`My site`");
    expect(r.body).toContain("Shown in the title");
    expect(r.body).toContain("**Fields marked as private information:** 2");
    expect(r.hidden).toBe(2);
    const json = JSON.parse(r.body.split("```json\n")[1].split("\n```")[0]);
    expect(json.regulus_store_request).toBe(1);
    expect(json.fields.find((f: { key: string }) => f.key === "TOKEN")).toMatchObject({ value: null, private: true });
    expect(json.fields.find((f: { key: string }) => f.key === "SITE")).toMatchObject({ value: "My site", private: false });
  });

  it("lists the components by service without the host side of a port or a path", () => {
    const r = buildStoreRequest(meta(fields));
    expect(r.body).toContain("| web | `ghcr.io/acme/web:1` | 80/tcp | /media |");
    expect(r.body).toContain("A web app | with a pipe");
  });

  it("an image flagged private is not named", () => {
    const r = buildStoreRequest(meta([field({ id: "image.web", kind: "image", key: "image", value: "registry.home.lan/app:1", private: true })]));
    expect(r.body).not.toContain("registry.home.lan");
  });

  it("opens the new-issue page of the Store with the text, or with the title only when it is too long", () => {
    const r = buildStoreRequest(meta(fields));
    expect(r.url.startsWith(`https://github.com/${STORE_REPO}/issues/new?title=`)).toBe(true);
    expect(r.url).toContain("&body=");
    expect(r.tooLong).toBe(false);
    const many = Array.from({ length: 200 }, (_, i) => field({ id: `env.web.K${i}`, key: `K${i}`, value: "value ".repeat(20) }));
    const big = buildStoreRequest(meta(many));
    expect(big.tooLong).toBe(true);
    expect(big.url).not.toContain("body=");
    expect(big.url.length).toBeLessThan(MAX_ISSUE_URL);
  });

  it("a backtick fence in a value cannot break out of the JSON block", () => {
    const r = buildStoreRequest(meta([field({ value: "```\n# injected" })]));
    expect(r.body.split("```").length).toBe(3);
  });
});

describe("what starts flagged", () => {
  it("the person's flag, the hub's hint and a path of the host", () => {
    expect(initialPrivate(field({ private: true }))).toBe(true);
    expect(initialPrivate(field({ hint: true }))).toBe(true);
    expect(initialPrivate(field({ kind: "volume", value: "/srv/x" }))).toBe(true);
    expect(initialPrivate(field({ kind: "volume", value: "./data" }))).toBe(false);
    expect(initialPrivate(field({ value: "My site" }))).toBe(false);
  });
});

describe("what the browser keeps", () => {
  it("keeps the settings and descriptions of an app, and forgets it", () => {
    saveAutomatedMeta(meta([field({ description: "d" })]));
    expect(loadAutomatedMeta("", "acme")?.fields[0].description).toBe("d");
    expect(loadAutomatedMeta("n2", "acme")).toBeNull();
    forgetAutomatedMeta("", "acme");
    expect(loadAutomatedMeta("", "acme")).toBeNull();
  });

  it("never keeps the value of a setting that is private or looks private", () => {
    const kept = forgetPrivateValues(meta([field({ id: "a", value: "pw", private: true }), field({ id: "b", value: "pw2", hint: true }), field({ id: "c", value: "ok" })]));
    expect(kept.fields.map((f) => f.value)).toEqual(["", "", "ok"]);
  });

  it("survives a browser with broken storage", () => {
    window.localStorage.setItem("regulus.automatedApps", "{not json");
    expect(loadAutomatedMeta("", "acme")).toBeNull();
    expect(() => saveAutomatedMeta(meta([]))).not.toThrow();
  });
});

describe("the form of the builder", () => {
  it("builds the address from the repository, branch and folder", () => {
    expect(repoAddress(" https://github.com/a/b/ ", "", "")).toBe("https://github.com/a/b");
    expect(repoAddress("https://github.com/a/b", "v1.2", "deploy/x/")).toBe("https://github.com/a/b/tree/v1.2/deploy/x");
    expect(repoAddress("https://github.com/a/b", "", "deploy")).toBe("https://github.com/a/b/tree/HEAD/deploy");
  });

  it("makes a name from the repository or leaves it empty", () => {
    expect(defaultName("My_Project.v2")).toBe("my_project-v2");
    expect(defaultName("x")).toBe("");
  });
});
