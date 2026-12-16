import { describe, expect, it } from "vitest";

import { exampleWork, renderFolder, templateProblem } from "./downloads.ts";

// The mock's folder preview should match the rules in docs/design/downloads.md
// closely enough to show the UI's validation messages.

describe("templateProblem", () => {
  it("accepts the default and every variable", () => {
    expect(templateProblem("{code}")).toBeNull();
    expect(templateProblem("{circle}/{sale_year}/{code} {title} {voice_actor} {work_type} {sale_date}")).toBeNull();
  });

  it("names what is wrong", () => {
    expect(templateProblem("")).toMatch(/1 to 200/);
    expect(templateProblem("x".repeat(201))).toMatch(/1 to 200/);
    expect(templateProblem("/abs/{code}")).toMatch(/relative/);
    expect(templateProblem("C:{code}")).toMatch(/relative/);
    expect(templateProblem("a//{code}")).toMatch(/empty segment/);
    expect(templateProblem("a/")).toMatch(/empty segment/);
    expect(templateProblem("../{code}")).toMatch(/\.\./);
    expect(templateProblem("{nope}")).toMatch(/Unknown variable \{nope\}/);
    expect(templateProblem("{code")).toMatch(/not part of a variable/);
    expect(templateProblem("code}")).toMatch(/not part of a variable/);
  });
});

describe("renderFolder", () => {
  it("renders the example work", () => {
    expect(renderFolder("{circle}/{code}", exampleWork)).toBe("Example circle/RJ01000001");
    expect(renderFolder("{sale_year}\\{code}", exampleWork)).toBe("2026/RJ01000001");
  });

  it("keeps values inside their segment and cleans them", () => {
    const work = { ...exampleWork, circle: "a/b\\c", title: ' Example: "title"? ', workType: null };
    expect(renderFolder("{circle}", work)).toBe("a b c");
    expect(renderFolder("{title}", work)).toBe("Example_ _title__");
    expect(renderFolder("{work_type}/{code}", work)).toBe("unknown/RJ01000001");
  });

  it("guards reserved names and long segments", () => {
    expect(renderFolder("{title}", { ...exampleWork, title: "con.txt" })).toBe("con_.txt");
    const long = renderFolder("{title}", { ...exampleWork, title: "あ".repeat(100) });
    expect(Buffer.byteLength(long, "utf8")).toBeLessThanOrEqual(200);
  });
});
