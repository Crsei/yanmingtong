import type { StorybookConfig } from '@storybook/react-vite';

const config: StorybookConfig = {
  framework: '@storybook/react-vite',
  stories: ['../stories/*.stories.tsx'],
  core: { disableTelemetry: true },
  async viteFinal(vite) {
    // Component review has no access to the app's development API proxy.
    return { ...vite, server: { ...vite.server, proxy: {} }, preview: { ...vite.preview, proxy: {} } };
  },
};
export default config;
