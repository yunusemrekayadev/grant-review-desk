import { randomUUID } from 'node:crypto'
import { expect, test, type Page } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

async function demo(page: Page, role: 'coordinator' | 'reviewer') {
  await page.goto('/en')
  await page.getByRole('button', { name: 'Explore as ' + role }).click()
  await expect(page.getByRole('heading', { name: 'Review overview' })).toBeVisible()
}

test('dashboard supports language switching, mobile layout, keyboard navigation and accessibility', async ({ page }) => {
  await demo(page, 'coordinator')
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Review overview' })).toBeVisible()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('link', { name: 'Skip to main content' })).toBeFocused()
  async function audit() {
    const results = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()
    expect(results.violations.map(({ id, nodes }) => ({ id, nodes: nodes.map(node => node.target) }))).toEqual([])
  }
  await audit()
  await page.setViewportSize({ width: 390, height: 844 })
  await page.getByRole('link', { name: 'Türkçe', exact: true }).click()
  await expect(page.locator('html')).toHaveAttribute('lang', 'tr')
  await expect(page.getByRole('heading', { name: 'Değerlendirmeye genel bakış' })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  await audit()
})

test('a coordinator uploads and assigns an application; the assigned reviewer downloads and submits', async ({ page }) => {
  await demo(page, 'coordinator')
  await page.getByRole('button', { name: 'New application' }).click()
  const title = 'Browser Community Grant ' + randomUUID().slice(0, 6)
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Application title').fill(title)
  await dialog.getByLabel('Organization').fill('Community Learning Group')
  await dialog.getByLabel('Requested amount (TRY)').fill('225000')
  await dialog.getByLabel('Project summary', { exact: true }).fill('A sample project for inclusive after-school workshops.')
  await dialog.getByRole('button', { name: 'Create application' }).click()
  await expect(page.getByRole('heading', { name: title })).toBeVisible()
  await page.getByLabel('Upload attachment').setInputFiles({ name: 'brief.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4\n%%EOF\n') })
  await expect(page.getByRole('link', { name: 'Download · brief.pdf' })).toBeVisible()
  await page.getByLabel('Choose a reviewer').selectOption({ label: 'Deniz Kaya' })
  await page.getByRole('button', { name: 'Assign reviewer' }).click()
  await expect(page.getByRole('status')).toHaveText('Reviewer assigned.')
  await expect(page.getByRole('button', { name: 'Record decision' })).toBeDisabled()

  await page.getByRole('button', { name: 'Sign out' }).click()
  await page.getByRole('button', { name: 'Explore as reviewer' }).click()
  await page.getByRole('searchbox', { name: 'Search applications' }).fill(title)
  await page.getByRole('button', { name: 'Open application · ' + title }).click()
  await expect(page.getByRole('heading', { name: 'My assessment' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Independent reviews' })).toHaveCount(0)
  const download = page.waitForEvent('download')
  await page.getByRole('link', { name: 'Download · brief.pdf' }).click()
  expect((await download).suggestedFilename()).toBe('brief.pdf')
  await page.getByLabel('Community impact').selectOption('4')
  await page.getByLabel('Delivery feasibility').selectOption('5')
  await page.getByLabel('Budget fit').selectOption('4')
  await page.getByLabel('Assessment notes').fill('Strong local partnerships and a clear delivery plan.')
  await page.getByRole('button', { name: 'Save draft' }).click()
  await expect(page.getByRole('status')).toHaveText('Draft saved.')
  await page.getByRole('button', { name: 'Submit review', exact: true }).click()
  await dialog.getByRole('button', { name: 'Submit review' }).click()
  await expect(page.getByRole('status')).toHaveText('Review submitted.')
  await expect(page.getByLabel('Community impact')).toBeDisabled()
})
