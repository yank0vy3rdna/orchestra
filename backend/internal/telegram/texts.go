package telegram

type texts struct {
	cmdSessions, cmdNew, cmdStop, cmdStatus, cmdClear, cmdHelp string

	help, notAuthorized, notInSession, interrupted, nothingRunning, queueCleared string
	useTopics, queued, unknownCommand                                            string
	bindBadCode, bindNeedForum, bindOK, bindNoTopicRights                        string
	noSessions, sessionsTitle, noProjects, chooseProject, expired                string
	sessionCreated, topicIntro, openWeb, openPR, fromWeb                         string
	done, cancelled, failed, steps                                               string
	statusNames                                                                  map[string]string
	filesInTopic, fileTooLarge, fileSaved                                        string
	resumed, resumedLimit, pausedLimit, pausedRetry, interrupted2, waitHM, waitM string
	openPreview, compacted, earlier                                              string
}

var en = texts{
	cmdSessions: "List sessions", cmdNew: "New session", cmdStop: "Interrupt the agent (in a session topic)",
	cmdStatus: "Session status (in a session topic)", cmdClear: "Clear queued prompts (in a session topic)", cmdHelp: "Help",
	help: "<b>Orchestra bot</b>\n\nEvery session has its own topic in this group. Write in a session topic to give the agent the next prompt; results are posted back to the topic.\n\n" +
		"/sessions — list sessions\n/new [task] — create a session (choose a project)\n/stop — interrupt the agent\n/status — session status\n/clear — clear queued prompts",
	notAuthorized:     "This bot works only in the group linked in Orchestra settings.",
	notInSession:      "Use this command inside a session topic.",
	interrupted:       "⏹ Interrupting the agent…",
	nothingRunning:    "The agent is not running right now.",
	queueCleared:      "🧹 Removed %d queued prompts.",
	useTopics:         "Write inside a session topic to talk to its agent, or create a session with /new.",
	queued:            "📥 Queued (%d in queue). It will run after the current task.",
	unknownCommand:    "Unknown command. /help",
	bindBadCode:       "Invalid or expired bind code. Generate a new one in Orchestra → Settings → Telegram.",
	bindNeedForum:     "This chat must be a group with <b>Topics</b> enabled (group settings → Topics).",
	bindOK:            "✅ Group linked to Orchestra. Session topics will be created here.",
	bindNoTopicRights: "⚠️ I can't create topics. Make me an administrator with the <b>Manage topics</b> permission.",
	noSessions:        "No sessions yet. Create one with /new.",
	sessionsTitle:     "Sessions",
	noProjects:        "No projects yet. Create a project in the web UI first.",
	chooseProject:     "Choose a project for the new session:",
	expired:           "Expired, try /new again",
	sessionCreated:    "✅ Session #%d created in <b>%s</b>. Its topic will appear in a moment.",
	topicIntro:        "🆕 <b>Session #%d</b> · %s\n%s\n\nThe environment is being prepared. Write your prompts in this topic.",
	openWeb:           "🌐 Open in web",
	openPR:            "🔀 Pull request",
	fromWeb:           "👤 <i>Prompt from web:</i>",
	done:              "Done", cancelled: "Interrupted", failed: "Error", steps: "%d steps",
	filesInTopic: "Send files inside a session topic — they will be placed into that session's container.",
	fileTooLarge: "❌ %s is larger than 20 MB (Telegram bot limit). Upload it via the web UI instead.",
	fileSaved:    "📎 Saved: <code>%s</code>\nThe agent will see it with your next message.",
	resumed:      "▶️ Continuing the interrupted work…",
	resumedLimit: "▶️ Usage limit has reset — continuing the work.",
	pausedLimit:  "⏸ <b>Claude subscription limit reached.</b>\nI'll continue automatically at %s UTC (in %s). Nothing to do on your side.\n<i>%s</i>",
	pausedRetry:  "🔁 Temporary error — retrying in %s (attempt %d/%d).\n<i>%s</i>",
	compacted:    "🗜 Context compacted (%s): %s → %s tokens. The agent may lose early details.", earlier: "💬 Earlier message in this turn",
	interrupted2: "♻️ Orchestra restarted while the agent was working — continuing automatically.",
	waitHM:       "%dh %02dm",
	waitM:        "%d min",
	openPreview:  "🌐 Preview",
	statusNames: map[string]string{"provisioning": "🛠 preparing environment", "ready": "🟢 waiting for a prompt",
		"working": "⏳ agent is working", "failed": "❌ provisioning failed"},
}

var ru = texts{
	cmdSessions: "Список сессий", cmdNew: "Новая сессия", cmdStop: "Прервать агента (в топике сессии)",
	cmdStatus: "Статус сессии (в топике сессии)", cmdClear: "Очистить очередь промптов (в топике сессии)", cmdHelp: "Помощь",
	help: "<b>Бот Orchestra</b>\n\nУ каждой сессии свой топик в этой группе. Пишите в топик сессии, чтобы дать агенту следующий промпт, — результаты придут туда же.\n\n" +
		"/sessions — список сессий\n/new [задача] — создать сессию (выбрать проект)\n/stop — прервать агента\n/status — статус сессии\n/clear — очистить очередь промптов",
	notAuthorized:     "Бот работает только в группе, привязанной в настройках Orchestra.",
	notInSession:      "Эта команда работает внутри топика сессии.",
	interrupted:       "⏹ Прерываю агента…",
	nothingRunning:    "Агент сейчас ничего не выполняет.",
	queueCleared:      "🧹 Удалено промптов из очереди: %d.",
	useTopics:         "Пишите в топике сессии, чтобы общаться с её агентом, или создайте сессию через /new.",
	queued:            "📥 В очереди (%d). Выполню после текущей задачи.",
	unknownCommand:    "Неизвестная команда. /help",
	bindBadCode:       "Неверный или устаревший код привязки. Сгенерируйте новый в Orchestra → Настройки → Telegram.",
	bindNeedForum:     "Нужна группа с включёнными <b>Темами</b> (настройки группы → Темы).",
	bindOK:            "✅ Группа привязана к Orchestra. Здесь будут создаваться топики сессий.",
	bindNoTopicRights: "⚠️ Я не могу создавать топики. Сделайте меня администратором с правом <b>Управление темами</b>.",
	noSessions:        "Сессий пока нет. Создайте через /new.",
	sessionsTitle:     "Сессии",
	noProjects:        "Проектов пока нет. Сначала создайте проект в веб-интерфейсе.",
	chooseProject:     "Выберите проект для новой сессии:",
	expired:           "Устарело, повторите /new",
	sessionCreated:    "✅ Сессия #%d создана в проекте <b>%s</b>. Топик появится через пару секунд.",
	topicIntro:        "🆕 <b>Сессия #%d</b> · %s\n%s\n\nОкружение готовится. Пишите промпты в этот топик.",
	openWeb:           "🌐 Открыть в вебе",
	openPR:            "🔀 Pull request",
	fromWeb:           "👤 <i>Промпт из веба:</i>",
	done:              "Готово", cancelled: "Прервано", failed: "Ошибка", steps: "шагов: %d",
	filesInTopic: "Отправляйте файлы в топик сессии — они попадут в контейнер этой сессии.",
	fileTooLarge: "❌ %s больше 20 МБ (ограничение ботов Telegram). Загрузите его через веб-интерфейс.",
	fileSaved:    "📎 Сохранено: <code>%s</code>\nАгент увидит файл вместе со следующим сообщением.",
	resumed:      "▶️ Продолжаю прерванную работу…",
	resumedLimit: "▶️ Лимит сброшен — продолжаю работу.",
	pausedLimit:  "⏸ <b>Лимит подписки Claude исчерпан.</b>\nПродолжу автоматически в %s UTC (через %s), ничего делать не нужно.\n<i>%s</i>",
	pausedRetry:  "🔁 Временная ошибка — повторю через %s (попытка %d/%d).\n<i>%s</i>",
	compacted:    "🗜 Контекст сжат (%s): %s → %s токенов. Агент может потерять ранние детали.", earlier: "💬 Более раннее сообщение в этом ходе",
	interrupted2: "♻️ Orchestra перезапустилась, пока агент работал, — продолжаю автоматически.",
	waitHM:       "%d ч %02d мин",
	waitM:        "%d мин",
	openPreview:  "🌐 Превью",
	statusNames: map[string]string{"provisioning": "🛠 готовлю окружение", "ready": "🟢 жду промпт",
		"working": "⏳ агент работает", "failed": "❌ ошибка подготовки"},
}
