CREATE INDEX news_event_timeline ON news_event(first_available_at DESC,id DESC);
CREATE INDEX calendar_event_timeline ON calendar_event(available_at DESC,source,event_key);
CREATE INDEX strategy_signal_timeline ON strategy_signal(evaluated_at DESC,id DESC);
