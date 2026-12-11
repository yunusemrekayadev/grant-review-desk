import { mkdir } from 'node:fs/promises'
import { chromium } from 'playwright'

const base = process.env.DESK_TEST_URL ?? 'http://127.0.0.1:4192'
const folder = 'docs/screenshots'
await mkdir(folder, { recursive: true })
const browser = await chromium.launch()
try {
  const desktop = await browser.newPage({ viewport: { width: 1440, height: 1000 } })
  await desktop.goto(base + '/en')
  await desktop.getByRole('button', { name: 'Explore as coordinator' }).click()
  await desktop.getByRole('heading', { name: 'Application queue' }).waitFor()
  await desktop.locator('.hero img').evaluate(image => image.decode())
  await desktop.evaluate(() => document.fonts.ready)
  await desktop.screenshot({ path: folder + '/coordinator-en.png', fullPage: true })
  await desktop.getByRole('button', { name: 'Open application · River Commons Restoration' }).click()
  await desktop.getByRole('heading', { name: 'Independent reviews' }).waitFor()
  await desktop.screenshot({ path: folder + '/assessment-en.png', fullPage: true })

  const mobile = await browser.newPage({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true })
  await mobile.goto(base + '/tr')
  await mobile.getByRole('button', { name: 'Değerlendirici olarak keşfet' }).click()
  await mobile.getByRole('button', { name: 'Başvuruyu aç · Mahalle Öğrenme Atölyeleri' }).click()
  await mobile.getByRole('heading', { name: 'Değerlendirmem' }).waitFor()
  await mobile.evaluate(() => document.fonts.ready)
  await mobile.screenshot({ path: folder + '/reviewer-tr-mobile.png', fullPage: true })
} finally {
  await browser.close()
}
