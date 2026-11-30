import { describe, expect, it } from "vitest";
import { parseDeps } from "./RoomTasks";

describe("parseDeps", () => {
  it("reads task numbers in any common form", () => {
    expect(parseDeps("1, 3")).toEqual([1, 3]);
    expect(parseDeps("#2 #2 x 0 4")).toEqual([2, 4]);
    expect(parseDeps("")).toEqual([]);
  });
});
