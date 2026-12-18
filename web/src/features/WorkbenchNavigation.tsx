import { Activity, CalendarDays, ChartNoAxesCombined, Newspaper, Radar, Settings2 } from 'lucide-react';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';

export const pageTitles = {
  market: '市场工作台', radar: '市场雷达', news: '新闻中心', calendar: '事件日历', strategy: '策略与告警', system: '系统',
};
export type WorkbenchPage = keyof typeof pageTitles;

const groups = [
  { label: '监控', items: [
    { id: 'market', label: '市场', icon: ChartNoAxesCombined },
    { id: 'radar', label: '雷达', icon: Radar },
  ] },
  { label: '情报', items: [
    { id: 'news', label: '新闻', icon: Newspaper },
    { id: 'calendar', label: '日历', icon: CalendarDays },
  ] },
  { label: '管理', items: [
    { id: 'strategy', label: '策略与告警', icon: Activity },
    { id: 'system', label: '系统', icon: Settings2 },
  ] },
] as const;

interface WorkbenchNavigationProps {
  page: WorkbenchPage;
  onNavigate: (page: WorkbenchPage) => void;
  collapsed?: boolean;
}

export function WorkbenchNavigation({ page, onNavigate, collapsed = false }: WorkbenchNavigationProps) {
  return (
    <nav className="workbench-nav" aria-label="工作台导航" data-collapsed={collapsed}>
      {groups.map(({ label, items }) => (
        <div className="nav-group" key={label}>
          <p>{label}</p>
          {items.map(({ id, label: name, icon: Icon }) => (
            <div key={id}>
              <Tooltip open={collapsed ? undefined : false}>
                <TooltipTrigger asChild>
                  <button type="button" className="nav-item" aria-current={page === id ? 'page' : undefined}
                    aria-label={name} onClick={() => onNavigate(id)}>
                    <Icon size={17} aria-hidden="true" />
                    <span>{name}</span>
                  </button>
                </TooltipTrigger>
                <TooltipContent side="right">{name}</TooltipContent>
              </Tooltip>
            </div>
          ))}
        </div>
      ))}
    </nav>
  );
}
