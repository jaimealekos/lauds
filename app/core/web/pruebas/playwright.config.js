import { defineConfig } from '@playwright/test';

export default defineConfig({
	testDir: './rendimiento',
	testMatch: '**/*.spec.js',
	timeout: 180_000,
	expect: { timeout: 10_000 },
	fullyParallel: false,
	workers: 1,
	retries: 0,
	reporter: [['list']],
	outputDir: './test-results',
	globalSetup: './rendimiento/global-setup.js',
	globalTeardown: './rendimiento/global-teardown.js',
	use: {
		headless: true,
		viewport: { width: 1440, height: 900 },
		deviceScaleFactor: 1,
		locale: 'es-ES',
		trace: 'retain-on-failure',
		screenshot: 'off',
		video: 'off',
	},
});
