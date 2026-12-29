import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, within } from 'storybook/test';

import { Status } from '@/models/status';
import ServerCard from './ServerCard';
import './IndexPage.css';

function ContainerMetricsPreview({ unavailable = false }: { unavailable?: boolean }) {
  const status = new Status({
    resourceScope: 'container',
    unavailableMetrics: unavailable ? ['uptime'] : [],
    uptime: 52624,
    appStats: { mem: 104857600, threads: 37, uptime: 50000 },
  });
  return (
    <div style={{ maxWidth: 1000, display: 'grid', gap: 16 }}>
      <ServerCard
        status={status}
        series={{ cpu: [], mem: [], diskUsage: [], netUp: [], netDown: [] }}
        onStopXray={() => {}}
        onRestartXray={() => {}}
        onOpenVersionSwitch={() => {}}
      />
    </div>
  );
}

const meta = {
  title: 'Monitoring/Container metrics',
  component: ContainerMetricsPreview,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
} satisfies Meta<typeof ContainerMetricsPreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Measured: Story = {
  args: { unavailable: false },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText('15h')).toBeVisible();
  },
};

export const Unavailable: Story = {
  args: { unavailable: true },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.queryByText('15h')).not.toBeInTheDocument();
    await expect(canvas.getAllByText('—').length).toBeGreaterThan(0);
  },
};
