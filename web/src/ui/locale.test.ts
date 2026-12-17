// English singular forms for count-phrased chrome (issue #228 P2).
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { tCount } from "./locale";

test("tCount: English uses the singular at exactly one", () => {
  setLocale("en");
  try {
    expect(tCount("status.tools.value", "status.tools.valueOne", 1)).toBe("1 call");
    expect(tCount("status.tools.value", "status.tools.valueOne", 2)).toBe("2 calls");
    expect(tCount("deliverable.count", "deliverable.countOne", 1)).toBe("1 file");
    expect(tCount("deliverable.count", "deliverable.countOne", 3)).toBe("3 files");
    expect(tCount("work.bots.groupCount", "work.bots.groupCountOne", 1)).toBe("1 item");
    expect(tCount("composer.queueCount", "composer.queueCountOne", 1)).toBe("1 item");
    expect(tCount("composer.queueCountA11y", "composer.queueCountA11yOne", 1)).toBe("Queued: 1 item");
  } finally {
    setLocale("zh-CN");
  }
});

test("tCount: Chinese keeps one count phrase for both numbers", () => {
  setLocale("zh-CN");
  expect(tCount("status.tools.value", "status.tools.valueOne", 1)).toBe("1 次");
  expect(tCount("status.tools.value", "status.tools.valueOne", 2)).toBe("2 次");
  expect(tCount("deliverable.count", "deliverable.countOne", 1)).toBe("1 个文件");
  expect(tCount("work.bots.groupCount", "work.bots.groupCountOne", 1)).toBe("1 条");
});
