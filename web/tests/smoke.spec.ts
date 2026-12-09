import { test, expect } from "@playwright/test";

test("studio core: tables tree -> grid -> edit -> diff -> apply -> relations -> sql -> chart", async ({ page }) => {
  await page.goto("/");

  // Sidebar tree shows demo source and tables with row counts
  await expect(page.getByRole("button", { name: /customers/i })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByRole("button", { name: /orders/i })).toBeVisible();

  // Click customers table -> paginated grid renders
  await page.getByRole("button", { name: /customers/i }).click();
  const firstEmailCell = page.locator(".ember-table tbody tr:first-child td:nth-child(3)");
  await expect(firstEmailCell).toBeVisible();

  // Edit a cell -> sticky pending bar -> Review & Apply -> ConfirmChange diff -> Apply
  await firstEmailCell.click();
  const input = page.locator(".ember-cell-input");
  await input.fill("studio-edit@example.com");
  await input.press("Enter");

  await expect(page.getByText(/1 change pending/i)).toBeVisible();
  await page.getByRole("button", { name: /Review & Apply/i }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.getByRole("button", { name: /^Apply$/i }).click();
  await expect(page.getByText(/Applied 1 change/i)).toBeVisible();

  // Relations tab -> ER diagram SVG renders with foreign key lines
  await page.getByRole("tab", { name: /Relations/i }).click();
  await expect(page.locator(".ember-er-svg")).toBeVisible();
  await expect(page.locator(".ember-er-edge")).not.toHaveCount(0);

  // SQL tab -> runs read-only SELECT
  await page.getByRole("tab", { name: /SQL/i }).click();
  await page.getByRole("button", { name: /Run/i }).click();
  await expect(page.locator(".ember-table tbody tr").first()).toBeVisible();

  // Chart this -> renders bar chart with real column name legend
  await page.getByRole("button", { name: /Chart this/i }).click();
  await expect(page.locator(".ember-chart-card")).toBeVisible();
});
