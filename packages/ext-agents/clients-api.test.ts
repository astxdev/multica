import { describe, expect, it } from "vitest";
import { parseClientDetail, parseClientKey, parseClients } from "./clients-api";

const record = { id: "c1", name: "ACME", services: null, brand: { palette: null } };

describe("clients api parsers", () => {
  it("defaults missing and null fields", () => {
    const [client] = parseClients([record]);
    expect(client?.services).toEqual([]);
    expect(client?.brand.palette).toEqual([]);
    expect(client?.has_key).toBe(false);
    expect(parseClientDetail(record)?.folders).toEqual([]);
  });

  it.each([null, "x", { error: "nope" }, [{ name: 1 }]])("survives a malformed response: %j", (bad) => {
    expect(parseClients(bad)).toEqual([]);
    expect(parseClientDetail(bad)).toBeNull();
    expect(parseClientKey(bad)).toBeNull();
  });
});
