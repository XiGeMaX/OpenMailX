const { chromium } = require("playwright");
const fs = require("fs");
const path = require("path");

const baseURL = process.env.OPENMAILX_BASE_URL || "http://127.0.0.1:8876";
const userSession = process.env.OPENMAILX_USER_SESSION || "";
const onlyDevice = process.env.OPENMAILX_CAPTURE_DEVICE || "";

if (!userSession) {
  throw new Error("OPENMAILX_USER_SESSION is required");
}

const devices = [
  { id: "desktop", viewport: { width: 1040, height: 820 } },
  { id: "phone", viewport: { width: 640, height: 1038 }, mobile: true },
  { id: "tablet", viewport: { width: 934, height: 924 } },
];

const outputRoot = path.resolve(__dirname, "assets", "real");

async function dismissToast(page) {
  const close = page.getByRole("button", { name: "关闭提示" });
  if (await close.count()) {
    const visible = await close.first().isVisible().catch(() => false);
    if (visible) await close.first().click();
  }
}

async function openFresh(page, device) {
  await page.goto(baseURL, { waitUntil: "domcontentloaded", timeout: 20000 });
  await page.waitForSelector(".nav-row", { timeout: 15000 });
  await page.waitForTimeout(1700);
  await dismissToast(page);
  await page.waitForTimeout(250);
}

async function openMainView(page, label, mobile) {
  const menu = page.getByRole("button", { name: "打开导航" });
  if (await menu.isVisible().catch(() => false)) await menu.click();
  await page.waitForTimeout(250);
  await page.getByRole("button", { name: new RegExp("^" + label) }).click();
  await page.waitForTimeout(1000);
  await dismissToast(page);
}

async function openFirstThread(page, mobile) {
  if (mobile) await page.keyboard.press("Escape");
  await page.getByText("The quiet launch issue is ready for review", { exact: true }).first().click();
  await page.waitForTimeout(850);
}

async function openSettingsSection(page, mobile) {
  const menu = page.getByRole("button", { name: "打开导航" });
  if (await menu.isVisible().catch(() => false)) await menu.click();
  await page.waitForTimeout(250);
  await page.locator(".profile-button").click();
  await page.waitForTimeout(650);
  await page.getByRole("button", { name: /MCP 与 REST/ }).click();
  await page.waitForTimeout(1100);
  await dismissToast(page);
}

async function captureFeature(browser, device, featureIndex) {
  const context = await browser.newContext({
    viewport: device.viewport,
    deviceScaleFactor: 2,
    colorScheme: "light",
    locale: "zh-CN",
    isMobile: Boolean(device.mobile),
    hasTouch: Boolean(device.mobile),
  });
  await context.addInitScript((token) => {
    localStorage.setItem("openmailx-user-session", token);
  }, userSession);
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => {
    if (message.type() === "error") errors.push(message.text());
  });

  await openFresh(page, device);

  if (featureIndex === 0) {
    await openMainView(page, "邮件", Boolean(device.mobile));
    if (!device.mobile) await openFirstThread(page, false);
  } else if (featureIndex === 1) {
    await openFirstThread(page, Boolean(device.mobile));
    await page.getByRole("button", { name: "翻译整封邮件" }).click();
    await page.waitForFunction(
      () => {
        const text = document.body.innerText;
        return text.includes("邮件译文") && text.includes("定价部分更易浏览");
      },
      undefined,
      { timeout: 30000 },
    );
    await page.waitForTimeout(900);
  } else if (featureIndex === 2) {
    await openMainView(page, "日历", Boolean(device.mobile));
  } else if (featureIndex === 3) {
    await openMainView(page, "待办", Boolean(device.mobile));
  } else {
    await openSettingsSection(page, Boolean(device.mobile));
  }

  const directory = path.join(outputRoot, device.id);
  fs.mkdirSync(directory, { recursive: true });
  const filename = path.join(directory, String(featureIndex + 1).padStart(2, "0") + ".png");
  await page.screenshot({ path: filename, fullPage: false });
  await context.close();

  if (errors.length) {
    throw new Error(`${device.id}/${featureIndex + 1}: ${errors.join(" | ")}`);
  }
  return { device: device.id, feature: featureIndex + 1, filename, viewport: device.viewport };
}

(async () => {
  const browser = await chromium.launch();
  const results = [];
  try {
    for (const device of devices.filter((item) => !onlyDevice || item.id === onlyDevice)) {
      for (let featureIndex = 0; featureIndex < 5; featureIndex += 1) {
        const result = await captureFeature(browser, device, featureIndex);
        results.push(result);
        console.log(`${result.device}/${String(result.feature).padStart(2, "0")}.png`);
      }
    }
  } finally {
    await browser.close();
  }
  const manifestPath = path.join(outputRoot, "manifest.json");
  const existing = fs.existsSync(manifestPath)
    ? JSON.parse(fs.readFileSync(manifestPath, "utf8")).results || []
    : [];
  const merged = new Map(existing.map((item) => [`${item.device}/${item.feature}`, item]));
  for (const item of results) merged.set(`${item.device}/${item.feature}`, item);
  fs.writeFileSync(
    manifestPath,
    JSON.stringify(
      {
        baseURL,
        generatedAt: new Date().toISOString(),
        results: [...merged.values()].sort((a, b) =>
          `${a.device}/${a.feature}`.localeCompare(`${b.device}/${b.feature}`),
        ),
      },
      null,
      2,
    ) + "\n",
  );
})().catch((error) => {
  console.error(error);
  process.exit(1);
});
