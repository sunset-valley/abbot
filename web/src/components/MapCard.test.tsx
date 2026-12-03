import { describe, expect, it } from "vitest";
import { mapPlace, mapPlaces } from "./MapCard";

describe("mapPlace", () => {
  it("reads the query of common Google Maps links", () => {
    expect(
      mapPlace("https://maps.google.com/?q=60+Coventry+Cir+NE,+Calgary")?.query,
    ).toBe("60 Coventry Cir NE, Calgary");
    expect(
      mapPlace(
        "https://www.google.com/maps/search/?api=1&query=Calgary%20Tower",
      )?.query,
    ).toBe("Calgary Tower");
    expect(
      mapPlace("https://www.google.com/maps/dir/?api=1&destination=Banff")
        ?.query,
    ).toBe("Banff");
    expect(
      mapPlace(
        "https://www.google.com/maps/place/Calgary+Tower/@51.04,-114.06,17z",
      )?.query,
    ).toBe("Calgary Tower");
    expect(
      mapPlace("https://www.google.com/maps/@51.0447,-114.0719,14z")?.query,
    ).toBe("51.0447,-114.0719");
  });

  it("ignores links that are not a place on Google Maps", () => {
    expect(mapPlace("https://www.google.com/search?q=pizza")).toBeNull();
    expect(mapPlace("https://example.com/maps?q=x")).toBeNull();
    expect(mapPlace("https://maps.app.goo.gl/abc")).toBeNull();
    expect(mapPlace("not a url")).toBeNull();
  });
});

describe("mapPlaces", () => {
  it("finds distinct places in a message, bare or in Markdown", () => {
    const body = [
      "导航链接已写入事件：https://maps.google.com/?q=60+Coventry+Cir+NE,+Calgary",
      "[again](https://maps.google.com/?q=60+Coventry+Cir+NE,+Calgary)",
      "and https://www.google.com/maps/search/?api=1&query=Banff.",
    ].join("\n");
    expect(mapPlaces(body).map((p) => p.query)).toEqual([
      "60 Coventry Cir NE, Calgary",
      "Banff",
    ]);
  });
});
