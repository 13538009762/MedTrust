import { test, expect } from '@playwright/test'

if (process.env.PW_EXECUTABLE_PATH) {
  test.use({
    launchOptions: {
      executablePath: process.env.PW_EXECUTABLE_PATH,
    },
  })
}

test.describe('Frontend Swiss Clinical Paper layout smoke tests', () => {
  for (const viewport of [
    { name: 'desktop-1440', width: 1440, height: 900 },
    { name: 'laptop-1280', width: 1280, height: 800 },
  ]) {
    test(`login and register views render cleanly without overflow (${viewport.name})`, async ({ page }) => {
      const pageErrors: string[] = []
      const runtimeConsoleErrors: string[] = []

      page.on('pageerror', (err) => {
        pageErrors.push(err.message)
      })
      page.on('console', (msg) => {
        if (msg.type() === 'error') {
          const text = msg.text()
          // 当本地后端未启动时，仅允许 /api/v1/auth/captcha 网络层日志，其余脚本或样式报错一律拦截
          if (
            !text.includes('Failed to fetch captcha') &&
            !text.includes('Failed to load resource') &&
            !text.includes('status of 500')
          ) {
            runtimeConsoleErrors.push(text)
          }
        }
      })

      await page.setViewportSize({ width: viewport.width, height: viewport.height })
      await page.goto('/login', { waitUntil: 'domcontentloaded' })

      const heroArea = page.locator('.hero-area')
      const loginCard = page.locator('.login-glass-card')
      await expect(heroArea).toBeVisible()
      await expect(loginCard).toBeVisible()

      // 校验视觉布局：左右两栏不发生水平溢出且无元素互相覆盖
      const layoutMetrics = await page.evaluate(() => {
        const doc = document.documentElement
        const hero = document.querySelector('.hero-area')?.getBoundingClientRect()
        const card = document.querySelector('.login-glass-card')?.getBoundingClientRect()
        return {
          scrollWidth: doc.scrollWidth,
          clientWidth: doc.clientWidth,
          heroRight: hero ? hero.right : 0,
          cardLeft: card ? card.left : 0,
        }
      })

      expect(layoutMetrics.scrollWidth).toBeLessThanOrEqual(layoutMetrics.clientWidth)
      expect(layoutMetrics.heroRight).toBeLessThanOrEqual(layoutMetrics.cardLeft)

      // 校验 Apple HIG 视觉基线与可访问性改造：主色对比度、Logo 克制不重复、验证码键盘可达
      const designChecks = await page.evaluate(() => {
        const loginBtn = document.querySelector('.login-btn')
        const emblemImgs = document.querySelectorAll('img[src="/emblem.png"]')
        const captchaBox = document.querySelector('.captcha-img-container')
        return {
          loginBtnBg: loginBtn ? getComputedStyle(loginBtn).backgroundColor : '',
          emblemCount: emblemImgs.length,
          captchaRole: captchaBox?.getAttribute('role') ?? null,
          captchaTabIndex: captchaBox?.getAttribute('tabindex') ?? null,
        }
      })

      expect(designChecks.loginBtnBg).toBe('rgb(3, 105, 161)')
      expect(designChecks.emblemCount).toBe(1)
      expect(designChecks.captchaRole).toBe('button')
      expect(designChecks.captchaTabIndex).toBe('0')

      // 切换至患者自主建档视图再切回登录视图，验证视图过渡正常（不提交表单或绕过验证码）
      await page.getByText('立即自主注册建档').click()
      await expect(page.getByText('患者自主建档注册')).toBeVisible()
      await page.getByText('返回系统登录').click()
      await expect(page.getByText('欢迎登录')).toBeVisible()

      expect(pageErrors).toEqual([])
      expect(runtimeConsoleErrors).toEqual([])
    })
  }
})
