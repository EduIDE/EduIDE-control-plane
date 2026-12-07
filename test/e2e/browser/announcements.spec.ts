import { expect, type Page, test } from "@playwright/test";

// Announcements (ADR 0025): alice has the realm role eduide-admin (test/e2e/realm.json), bob has not.
const MESSAGE = `e2e announcement ${Date.now()}`;

// datetime-local value in the local time of the browser, which is the time of this process.
const local = (offsetMs: number) => {
  const d = new Date(Date.now() + offsetMs);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};

// Opens a landing page URL, signs in as alice at Keycloak when asked to, and waits for `ready`.
async function open(page: Page, url: string, ready: ReturnType<Page["locator"]>) {
  await page.goto(url);
  const form = page.locator("#username");
  await form.or(ready).first().waitFor({ timeout: 60_000 });
  if (await form.isVisible()) {
    await form.fill("alice");
    await page.fill("#password", "alice");
    await page.click("#kc-login");
  }
  await ready.waitFor({ timeout: 60_000 });
}

test("create, show, dismiss and delete an announcement", async ({ page }) => {
  test.skip(process.env.E2E_SKIP_BROWSER === "1", "E2E_SKIP_BROWSER=1");

  await open(page, "https://ide.e2e.test/admin/announcements", page.getByRole("button", { name: "New announcement" }));
  await page.getByRole("button", { name: "New announcement" }).click();
  await page.getByLabel("Message").fill(MESSAGE);
  await page.getByLabel("Show from").fill(local(-60_000));
  await page.getByLabel("Show until").fill(local(30 * 60_000));
  await expect(page.getByLabel("Also show in running IDEs")).not.toBeChecked();
  await page.getByRole("button", { name: "Save", exact: true }).click();

  const row = page.locator("li.a-ann").filter({ hasText: MESSAGE });
  await expect(row).toBeVisible();
  await expect(row).toContainText("alice");

  // The public status is cached for 15 s by the service.
  await expect(async () => {
    await page.goto("https://ide.e2e.test/status");
    await expect(page.getByText(MESSAGE)).toBeVisible({ timeout: 3_000 });
  }).toPass({ timeout: 60_000 });

  await page.getByRole("button", { name: "Dismiss announcement" }).click();
  await expect(page.getByText(MESSAGE)).toHaveCount(0);
  await page.reload();
  await expect(page.locator("header .brand")).toBeVisible({ timeout: 30_000 });
  await expect(page.getByText(MESSAGE)).toHaveCount(0);

  await page.goto("https://ide.e2e.test/admin/announcements");
  await page.locator("li.a-ann").filter({ hasText: MESSAGE }).getByRole("button", { name: "Delete" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
  await expect(page.locator("li.a-ann").filter({ hasText: MESSAGE })).toHaveCount(0);
});
