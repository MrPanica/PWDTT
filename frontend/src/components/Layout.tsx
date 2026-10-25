import { Outlet, useLocation } from 'react-router-dom';
import Sidebar from './Sidebar';

export default function Layout() {
  const { pathname } = useLocation();

  return (
    <div style={{ display: 'flex', height: '100vh', background: 'var(--surface)', boxSizing: 'border-box' }}>
      <Sidebar pathname={pathname} />
      <div style={{ flex: 1, display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
        <Outlet />
      </div>
    </div>
  );
}
