import { App as AntApp, ConfigProvider, theme } from 'antd';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { Workbench } from '../features/workbench/Workbench';
import './styles.css';

const container = document.getElementById('root');
if (!container) throw new Error('Missing application root');

createRoot(container).render(
  <StrictMode>
    <ConfigProvider
      theme={{ algorithm: theme.darkAlgorithm, token: { colorPrimary: '#3b82f6', borderRadius: 8 } }}
    >
      <AntApp>
        <Workbench />
      </AntApp>
    </ConfigProvider>
  </StrictMode>,
);
