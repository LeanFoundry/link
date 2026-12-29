import type { ReactNode } from 'react';
import { Alert } from 'antd';

import './PageHeader.css';

interface PageHeaderProps {
  title: string;
  actions?: ReactNode;
  unsavedNotice?: string;
}

export default function PageHeader({ title, actions, unsavedNotice }: PageHeaderProps) {
  return (
    <div className="page-header">
      <div className="page-header-bar">
        <h2 className="page-header-title">{title}</h2>
        {actions && <div className="page-header-actions">{actions}</div>}
      </div>
      {unsavedNotice && <Alert type="warning" showIcon title={unsavedNotice} />}
    </div>
  );
}
