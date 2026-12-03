const messagesElement = document.getElementById("messages");
const form = document.getElementById("chat-form");
const input = document.getElementById("message-input");
const connection = document.getElementById("connection");
const sendButton = document.getElementById("send-button");
const chatList = document.getElementById("chat-list");
const newChatButton = document.getElementById("new-chat-button");
const newChatDialog = document.getElementById("new-chat-dialog");
const createChatForm = document.getElementById("create-chat-form");
const cancelNewChat = document.getElementById("cancel-new-chat");

const renameChatDialog = document.getElementById("rename-chat-dialog");
const renameChatForm = document.getElementById("rename-chat-form");
const renameChatInput = document.getElementById("rename-chat-input");
const cancelRenameChat = document.getElementById("cancel-rename-chat");

const deleteChatDialog = document.getElementById("delete-chat-dialog");
const deleteChatDescription = document.getElementById("delete-chat-description");
const cancelDeleteChat = document.getElementById("cancel-delete-chat");
const confirmDeleteChat = document.getElementById("confirm-delete-chat");

const STORAGE_KEY = "ru-llm-router-dialogs";
const OLD_STORAGE_KEY = "ru-llm-router-chat";
const BACKUP_STORAGE_KEY = STORAGE_KEY + "-backup";
let loadedSnapshot = null;
let storageBlocked = true;
let storageWarning = "";

const originalSendButtonText = sendButton.textContent;
const originalInputPlaceholder = input.placeholder;

let chats = [];
let activeChatId = null;
let availableConnections = [];
const connectionLabels = new Map();
let isSending = false;
let chatIdToDelete = null;
let chatIdToRename = null;
let editingMessage = null;

/* Кнопка отмены режима редактирования */

const cancelEditButton = document.createElement("button");
cancelEditButton.type = "button";
cancelEditButton.className = "cancel-edit-button";
cancelEditButton.textContent = "Отмена";
cancelEditButton.hidden = true;
cancelEditButton.addEventListener("click", cancelMessageEdit);

form.insertBefore(cancelEditButton, sendButton);

function createChat(model) {
    return {
        id: Date.now().toString() + Math.random().toString(36).slice(2),
        title: "Новый диалог",
        model: model,
        messages: []
    };
}

function getActiveChat() {
    return chats.find(chat => chat.id === activeChatId);
}

/* Возвращает индекс последнего сообщения пользователя в чате. */

function getLastUserMessageIndex(chat) {
    for (let i = chat.messages.length - 1; i >= 0; i--) {
        if (chat.messages[i].role === "user") {
            return i;
        }
    }

    return -1;
}

function validateState(state) {
    if (!state || !Array.isArray(state.chats)) throw new Error("Некорректная история диалогов");
    const ids = new Set();
    for (const chat of state.chats) {
        if (!chat || typeof chat.id !== "string" || !chat.id || ids.has(chat.id) ||
            typeof chat.title !== "string" || typeof chat.model !== "string" || !chat.model.trim() ||
            !Array.isArray(chat.messages) || chat.messages.some(message =>
                !message || !["user", "assistant", "system"].includes(message.role) ||
                typeof message.content !== "string")) {
            throw new Error("Повреждённый диалог; исходные данные сохранены");
        }
        ids.add(chat.id);
    }
    return state;
}

function showStorageWarning(message) {
    storageWarning = message;
    let warning = document.getElementById("storage-warning");
    if (!warning) {
        warning = document.createElement("div");
        warning.id = "storage-warning";
        warning.className = "system";
        warning.setAttribute("role", "alert");
        form.before(warning);
    }
    warning.textContent = message;
}

function saveState() {
    if (storageBlocked) return false;
    try {
        const current = localStorage.getItem(STORAGE_KEY);
        if (current !== loadedSnapshot) {
            storageBlocked = true;
            throw new Error("История изменилась вне этой вкладки. Сохраните нужный текст и обновите страницу.");
        }
        const next = JSON.stringify(validateState({chats, activeChatId}));
        if (current === next) return true;
        if (current !== null) {
            validateState(JSON.parse(current));
            localStorage.setItem(BACKUP_STORAGE_KEY, current);
        }
        localStorage.setItem(STORAGE_KEY, next);
        loadedSnapshot = next;
        return true;
    } catch (error) {
        storageBlocked = true;
        showStorageWarning("История не сохранена: " + error.message + ". Не закрывайте страницу, пока не скопируете новые сообщения.");
        setSendingState(isSending);
        return false;
    }
}

function getModelName(model) {
    return connectionLabels.get(model) || model;
}

function isConnectionAvailable(model) {
    return availableConnections.some(item => item.name === model);
}

async function loadConnections() {
    const response = await fetch("/v1/connections");
    const data = await response.json();

    if (!response.ok) {
        throw new Error(data.error?.message || "Не удалось загрузить подключения");
    }

    if (!Array.isArray(data.connections)) {
        throw new Error("В конфигурации не найдено ни одного подключения");
    }

    availableConnections = data.connections;
    connection.replaceChildren();

    availableConnections.forEach(item => {
        const option = document.createElement("option");
        option.value = item.name;
        option.textContent = `${item.name} — ${item.provider} (${item.model})`;
        connectionLabels.set(item.name, option.textContent);
        connection.appendChild(option);
    });

    connection.disabled = false;
}

function closeChatMenus() {
    document.querySelectorAll(".chat-context-menu").forEach(menu => {
        menu.remove();
    });
}

function openDeleteChatDialog(chat) {
    if (isSending || editingMessage || storageBlocked) return;

    chatIdToDelete = chat.id;

    deleteChatDescription.textContent =
        `Вы действительно хотите удалить чат «${chat.title}»? Все сообщения в нём будут потеряны.`;

    deleteChatDialog.showModal();
}

function openRenameChatDialog(chat) {
    if (isSending || editingMessage || storageBlocked) return;

    chatIdToRename = chat.id;
    renameChatInput.value = chat.title;
    renameChatDialog.showModal();
    renameChatInput.focus();
    renameChatInput.select();
}

function renderChatList() {
    chatList.innerHTML = "";

    const groups = new Map();

    chats.forEach(chat => {
        const modelName = getModelName(chat.model) +
            (isConnectionAvailable(chat.model) ? "" : " — недоступно");

        if (!groups.has(modelName)) {
            groups.set(modelName, []);
        }

        groups.get(modelName).push(chat);
    });

    groups.forEach((modelChats, modelName) => {
        const group = document.createElement("div");
        group.className = "chat-group";

        const title = document.createElement("div");
        title.className = "chat-group-title";
        title.textContent = modelName;

        group.appendChild(title);

        modelChats.forEach(chat => {
            const entry = document.createElement("div");
            entry.className = "chat-entry";

            const button = document.createElement("button");
            button.className = "chat-item";
            button.type = "button";

            if (chat.id === activeChatId) {
                button.classList.add("active");
            }

            button.textContent = chat.title;
            button.title = chat.title;

            button.addEventListener("click", () => {
                if (isSending || editingMessage) return;

                activeChatId = chat.id;
                connection.value = chat.model;

                renderChat();
            });

            const menuButton = document.createElement("button");
            menuButton.className = "chat-menu-button";
            menuButton.type = "button";
            menuButton.textContent = "⋯";
            menuButton.title = "Управление чатом";
            menuButton.setAttribute("aria-label", "Управление чатом");

            menuButton.addEventListener("click", event => {
                event.stopPropagation();

                if (isSending || editingMessage || storageBlocked) return;

                const existingMenu = entry.querySelector(".chat-context-menu");

                if (existingMenu) {
                    existingMenu.remove();
                    return;
                }

                closeChatMenus();

                const menu = document.createElement("div");
                menu.className = "chat-context-menu";

                const renameButton = document.createElement("button");
                renameButton.type = "button";
                renameButton.className = "rename-chat-action";
                renameButton.textContent = "Переименовать";

                renameButton.addEventListener("click", () => {
                    menu.remove();
                    openRenameChatDialog(chat);
                });

                const deleteButton = document.createElement("button");
                deleteButton.type = "button";
                deleteButton.textContent = "Удалить чат";

                deleteButton.addEventListener("click", () => {
                    menu.remove();
                    openDeleteChatDialog(chat);
                });

                menu.appendChild(renameButton);
                menu.appendChild(deleteButton);
                entry.appendChild(menu);
            });

            entry.appendChild(button);
            entry.appendChild(menuButton);
            group.appendChild(entry);
        });

        chatList.appendChild(group);
    });
}

function createEditIcon() {
    const icon = document.createElementNS("http://www.w3.org/2000/svg", "svg");

    icon.setAttribute("viewBox", "0 0 24 24");
    icon.setAttribute("aria-hidden", "true");
    icon.setAttribute("focusable", "false");

    const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute(
        "d",
        "M16.5 3.5a2.12 2.12 0 0 1 3 3L8 18l-4 1 1-4Z"
    );
    path.setAttribute("stroke", "currentColor");
    path.setAttribute("stroke-width", "1.8");
    path.setAttribute("stroke-linecap", "round");
    path.setAttribute("stroke-linejoin", "round");
    path.setAttribute("fill", "none");

    const line = document.createElementNS("http://www.w3.org/2000/svg", "path");
    line.setAttribute("d", "M14.5 5.5l4 4");
    line.setAttribute("stroke", "currentColor");
    line.setAttribute("stroke-width", "1.8");
    line.setAttribute("stroke-linecap", "round");

    icon.append(path, line);
    return icon;
}

/* Иконка копирования и галочка после успешного копирования. */

function createCopyIcon(copied = false) {
    const icon = document.createElementNS(
        "http://www.w3.org/2000/svg",
        "svg"
    );

    icon.setAttribute("viewBox", "0 0 24 24");
    icon.setAttribute("width", "18");
    icon.setAttribute("height", "18");
    icon.setAttribute("fill", "none");
    icon.setAttribute("stroke", "currentColor");
    icon.setAttribute("stroke-width", "1.8");
    icon.setAttribute("stroke-linecap", "round");
    icon.setAttribute("stroke-linejoin", "round");
    icon.setAttribute("aria-hidden", "true");
    icon.setAttribute("focusable", "false");

    if (copied) {
        const check = document.createElementNS(
            "http://www.w3.org/2000/svg",
            "path"
        );

        check.setAttribute("d", "M5 12.5l4 4L19 6.5");
        icon.appendChild(check);
    } else {
        const back = document.createElementNS(
            "http://www.w3.org/2000/svg",
            "rect"
        );

        back.setAttribute("x", "8");
        back.setAttribute("y", "8");
        back.setAttribute("width", "12");
        back.setAttribute("height", "12");
        back.setAttribute("rx", "2");

        const front = document.createElementNS(
            "http://www.w3.org/2000/svg",
            "path"
        );

        front.setAttribute(
            "d",
            "M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"
        );

        icon.append(back, front);
    }

    return icon;
}

function renderAssistantMarkdown(messageElement, content) {
    // Без библиотек показываем ответ как безопасный обычный текст.
    if (
        !window.marked ||
        !window.DOMPurify ||
        !window.hljs
    ) {
        messageElement.textContent = content;
        return;
    }

    const markdownHtml = window.marked.parse(content, {
        gfm: true,
        breaks: true
    });

    // Не вставляем необработанный HTML из ответа модели в страницу.
    messageElement.innerHTML = window.DOMPurify.sanitize(markdownHtml);

    messageElement.querySelectorAll("pre code").forEach(codeElement => {
        const codeBlock = codeElement.closest("pre");

        if (!codeBlock || !codeBlock.parentNode) {
            return;
        }

        const wrapper = document.createElement("div");
        wrapper.className = "code-block";

        codeBlock.parentNode.insertBefore(wrapper, codeBlock);
        wrapper.appendChild(codeBlock);

        window.hljs.highlightElement(codeElement);

        const copyButton = document.createElement("button");
        copyButton.type = "button";
        copyButton.className = "copy-code-button";
        copyButton.title = "Копировать код";
        copyButton.setAttribute("aria-label", "Копировать код");
        copyButton.appendChild(createCopyIcon());

        copyButton.addEventListener("click", async () => {
            const code = codeElement.textContent;

            try {
                await navigator.clipboard.writeText(code);

                copyButton.replaceChildren(createCopyIcon(true));
                copyButton.classList.add("copied");
                copyButton.title = "Скопировано";
                copyButton.setAttribute("aria-label", "Скопировано");
            } catch {
                copyButton.title = "Не удалось скопировать";
                copyButton.setAttribute(
                    "aria-label",
                    "Не удалось скопировать"
                );
            }

            copyButton.disabled = true;

            window.setTimeout(() => {
                copyButton.replaceChildren(createCopyIcon());
                copyButton.classList.remove("copied");
                copyButton.title = "Копировать код";
                copyButton.setAttribute("aria-label", "Копировать код");
                copyButton.disabled = false;
            }, 1500);
        });

        wrapper.appendChild(copyButton);
    });
}

function addMessage(role, content, model = null, chat = null, messageIndex = -1) {
    const row = document.createElement("div");
    row.className = "message-row " + role;

    if (role === "assistant" && model) {
        const label = document.createElement("div");
        label.className = "message-label";
        label.textContent = getModelName(model);
        row.appendChild(label);
    }

    const message = document.createElement("div");
    message.className = "message";

    if (role === "assistant") {
        renderAssistantMarkdown(message, content);
    } else {
        message.textContent = content;
    }

    row.appendChild(message);

    const isLastUserMessage =
        role === "user" &&
        chat &&
        isConnectionAvailable(chat.model) &&
        messageIndex >= 0 &&
        messageIndex === getLastUserMessageIndex(chat);

    if (isLastUserMessage) {
        const editButton = document.createElement("button");
        editButton.type = "button";
        editButton.className = "edit-message-button";
        editButton.title = "Редактировать последнее сообщение";
        editButton.setAttribute(
            "aria-label",
            "Редактировать последнее сообщение"
        );
        editButton.appendChild(createEditIcon());

        editButton.addEventListener("click", () => {
            startMessageEdit(chat.id, messageIndex);
        });

        row.appendChild(editButton);
    }

    messagesElement.appendChild(row);
}

function renderChat() {
    const chat = getActiveChat();

    messagesElement.innerHTML = "";

    if (!chat || chat.messages.length === 0) {
        const empty = document.createElement("div");
        empty.className = "system";
        empty.textContent = "Напишите первое сообщение, чтобы начать диалог.";
        messagesElement.appendChild(empty);
    } else {
        chat.messages.forEach((message, index) => {
            addMessage(
                message.role,
                message.content,
                message.model,
                chat,
                index
            );
        });
    }

    if (chat && !isConnectionAvailable(chat.model)) {
        const warning = document.createElement("div");
        warning.className = "system";
        warning.setAttribute("role", "status");
        warning.textContent = `Подключение «${chat.model}» недоступно. История сохранена. Верните подключение в конфигурацию и обновите страницу.`;
        messagesElement.appendChild(warning);
    }
    setSendingState(isSending);
    renderChatList();
    messagesElement.scrollTop = messagesElement.scrollHeight;
}

function createNewChat(model = connection.value || availableConnections[0]?.name) {
    if (storageBlocked || !isConnectionAvailable(model)) return;

    const chat = createChat(model);

    chats.unshift(chat);
    activeChatId = chat.id;
    connection.value = model;

    renderChat();
    saveState();
}

function deleteActiveChat() {
    if (!chatIdToDelete || isSending || editingMessage || storageBlocked) return;

    const deletedChatId = chatIdToDelete;

    chats = chats.filter(chat => chat.id !== deletedChatId);

    if (activeChatId === deletedChatId) {
        activeChatId = chats.length > 0 ? chats[0].id : null;
    }

    chatIdToDelete = null;
    deleteChatDialog.close();

    if (!getActiveChat() && availableConnections.length) {
        createNewChat(availableConnections[0]?.name);
    } else {
        connection.value = getActiveChat()?.model || "";
        renderChat();
        saveState();
    }
}

function setSendingState(sending) {
    isSending = sending;
    const chat = getActiveChat();
    const unavailable = storageBlocked || !chat || !isConnectionAvailable(chat.model);
    sendButton.disabled = sending || unavailable;
    input.disabled = unavailable;
    connection.disabled = sending;
    newChatButton.disabled = sending || storageBlocked || availableConnections.length === 0;
    cancelEditButton.disabled = sending;
}

function startMessageEdit(chatId, messageIndex) {
    if (isSending || editingMessage || storageBlocked) return;

    const chat = chats.find(item => item.id === chatId);

    if (!chat || chat.id !== activeChatId || !isConnectionAvailable(chat.model)) return;

    const message = chat.messages[messageIndex];

    // Разрешаем редактирование только последнего сообщения пользователя.
    if (
        !message ||
        message.role !== "user" ||
        messageIndex !== getLastUserMessageIndex(chat)
    ) {
        return;
    }

    editingMessage = {
        chatId,
        messageIndex,
        originalText: message.content,
        previousDraft: input.value
    };

    input.value = message.content;
    input.placeholder = "Измените сообщение…";
    input.classList.add("editing-message-input");

    sendButton.textContent = "Сохранить";
    sendButton.classList.add("save-edit-button");

    cancelEditButton.hidden = false;
    form.classList.add("editing-message-form");

    input.focus();
    input.setSelectionRange(input.value.length, input.value.length);
}

function cancelMessageEdit() {
    if (!editingMessage) return;

    input.value = editingMessage.previousDraft;
    editingMessage = null;

    input.placeholder = originalInputPlaceholder;
    input.classList.remove("editing-message-input");

    sendButton.textContent = originalSendButtonText;
    sendButton.classList.remove("save-edit-button");

    cancelEditButton.hidden = true;
    form.classList.remove("editing-message-form");

    input.focus();
}

async function saveMessageEdit() {
    if (!editingMessage || isSending || storageBlocked) return;

    const state = editingMessage;
    const chat = chats.find(item => item.id === state.chatId);

    if (!chat || !isConnectionAvailable(chat.model)) {
        cancelMessageEdit();
        return;
    }

    const message = chat.messages[state.messageIndex];

    // Повторно проверяем индекс перед изменением истории.
    if (
        !message ||
        message.role !== "user" ||
        state.messageIndex !== getLastUserMessageIndex(chat)
    ) {
        cancelMessageEdit();
        return;
    }

    const newText = input.value.trim();

    if (!newText) {
        input.focus();
        return;
    }

    if (newText === message.content) {
        cancelMessageEdit();
        return;
    }

    message.content = newText;

    /*
     * Удаляем только непосредственный ответ ассистента на последнее
     * сообщение пользователя. Предыдущая переписка не затрагивается.
     */
    const nextMessage = chat.messages[state.messageIndex + 1];

    if (nextMessage?.role === "assistant") {
        chat.messages.splice(state.messageIndex + 1, 1);
    }

    // Обновляем название, если оно было автоматически создано из первого сообщения.
    if (state.messageIndex === 0) {
        const previousTitle = chat.title;

        const previousMessageTitle = state.originalText.length > 35
            ? state.originalText.slice(0, 35).trimEnd() + "..."
            : state.originalText;

        if (
            previousTitle === "Новый диалог" ||
            previousTitle === previousMessageTitle
        ) {
            chat.title = newText.slice(0, 35);

            if (newText.length > 35) {
                chat.title += "...";
            }
        }
    }

    editingMessage = null;
    input.value = "";

    input.placeholder = originalInputPlaceholder;
    input.classList.remove("editing-message-input");

    sendButton.textContent = originalSendButtonText;
    sendButton.classList.remove("save-edit-button");

    cancelEditButton.hidden = true;
    form.classList.remove("editing-message-form");

    const saved = saveState();
    renderChat();
    if (!saved) return;

    await requestAssistantResponse(chat, chat.model);
}

async function requestAssistantResponse(chat, selectedConnection) {
    if (storageBlocked || isSending || selectedConnection !== chat.model || !isConnectionAvailable(selectedConnection)) return;

    setSendingState(true);

    try {
        const apiMessages = chat.messages.map(message => ({
            role: message.role,
            content: message.content
        }));

        const response = await fetch("/v1/chat/completions", {
            method: "POST",
            headers: {
                "Content-Type": "application/json"
            },
            body: JSON.stringify({
                model: selectedConnection,
                messages: apiMessages
            })
        });

        const data = await response.json();

        if (!response.ok) {
            throw new Error(data.error?.message || "Ошибка сервера");
        }

        const answer = data.choices?.[0]?.message?.content;

        if (!answer) {
            throw new Error("Сервер вернул пустой ответ");
        }

        chat.messages.push({
            role: "assistant",
            content: answer,
            model: selectedConnection
        });

        saveState();

        if (chat.id === activeChatId) {
            renderChat();
        }
    } catch (error) {
        if (chat.id === activeChatId) {
            addMessage("system", "Ошибка: " + error.message);
        }
    } finally {
        setSendingState(false);
        input.focus();
    }
}

function loadState() {
    loadedSnapshot = localStorage.getItem(STORAGE_KEY);
    if (loadedSnapshot !== null) {
        const state = validateState(JSON.parse(loadedSnapshot));
        chats = state.chats;
        activeChatId = state.activeChatId;
    } else {
        // Не создаём новую историю поверх отсутствующего основного ключа,
        // если существует резервная копия.
        if (localStorage.getItem(BACKUP_STORAGE_KEY) !== null) {
            throw new Error("Основная история отсутствует, резервная копия сохранена");
        }
        const oldSaved = localStorage.getItem(OLD_STORAGE_KEY);
        if (oldSaved !== null) {
            const oldState = JSON.parse(oldSaved);
            if (!oldState || !Array.isArray(oldState.history)) throw new Error("Повреждена старая история");
            const model = typeof oldState.connection === "string" && oldState.connection.trim()
                ? oldState.connection : "Неизвестное подключение";
            const chat = createChat(model);
            chat.messages = oldState.history.map(message => ({
                role: message.role, content: message.content,
                model: message.role === "assistant" ? model : null
            }));
            chat.title = chat.messages.find(message => message.role === "user")?.content.slice(0, 35) || "Старый диалог";
            validateState({chats: [chat]});
            if (chat.messages.length) chats = [chat];
        }
    }
    if (!getActiveChat()) activeChatId = chats[0]?.id || null;
    if (!getActiveChat() && availableConnections.length) {
        const chat = createChat(availableConnections[0].name);
        chats.push(chat);
        activeChatId = chat.id;
    }
    storageBlocked = false;
    connection.value = getActiveChat()?.model || "";
    renderChat();
    // Загрузка страницы сама по себе не меняет сохранённые данные.
}

// Создание нового чата

newChatButton.addEventListener("click", () => {
    if (isSending || editingMessage || storageBlocked) return;
    if (!isConnectionAvailable(connection.value)) {
        connection.value = availableConnections[0]?.name || "";
    }
    newChatDialog.showModal();
});

cancelNewChat.addEventListener("click", () => {
    newChatDialog.close();
});

createChatForm.addEventListener("submit", event => {
    event.preventDefault();

    if (isSending || editingMessage || storageBlocked) return;

    createNewChat(connection.value);
    newChatDialog.close();
    input.focus();
});

// Переименование чата

cancelRenameChat.addEventListener("click", () => {
    chatIdToRename = null;
    renameChatDialog.close();
});

renameChatForm.addEventListener("submit", event => {
    event.preventDefault();

    if (!chatIdToRename || isSending || editingMessage || storageBlocked) return;

    const newTitle = renameChatInput.value.trim();

    if (!newTitle) {
        renameChatInput.focus();
        return;
    }

    const chat = chats.find(item => item.id === chatIdToRename);

    if (chat) {
        chat.title = newTitle;
        renderChatList();
        saveState();
    }

    chatIdToRename = null;
    renameChatDialog.close();
});

renameChatDialog.addEventListener("click", event => {
    if (event.target === renameChatDialog) {
        chatIdToRename = null;
        renameChatDialog.close();
    }
});

renameChatDialog.addEventListener("cancel", () => {
    chatIdToRename = null;
});

// Удаление чата

cancelDeleteChat.addEventListener("click", () => {
    chatIdToDelete = null;
    deleteChatDialog.close();
});

confirmDeleteChat.addEventListener("click", deleteActiveChat);

deleteChatDialog.addEventListener("click", event => {
    if (event.target === deleteChatDialog) {
        chatIdToDelete = null;
        deleteChatDialog.close();
    }
});

deleteChatDialog.addEventListener("cancel", () => {
    chatIdToDelete = null;
});

// Отправка сообщения или сохранение изменений

form.addEventListener("submit", async event => {
    event.preventDefault();

    if (isSending || storageBlocked) return;

    if (editingMessage) {
        await saveMessageEdit();
        return;
    }

    const text = input.value.trim();

    if (!text) return;

    const chat = getActiveChat();
    if (!chat || !isConnectionAvailable(chat.model)) return;

    chat.messages.push({
        role: "user",
        content: text,
        model: null
    });

    if (chat.title === "Новый диалог") {
        chat.title = text.slice(0, 35);

        if (text.length > 35) {
            chat.title += "...";
        }
    }

    input.value = "";

    const saved = saveState();
    renderChat();
    if (!saved) return;

    await requestAssistantResponse(chat, chat.model);
});

// Enter отправляет сообщение или сохраняет изменения.
// Shift + Enter переносит строку.

input.addEventListener("keydown", event => {
    if (event.key === "Enter" && !event.shiftKey) {
        event.preventDefault();
        form.requestSubmit();
    }

    if (event.key === "Escape" && editingMessage) {
        cancelMessageEdit();
    }
});

// Если начать печатать вне поля ввода, фокус перейдёт в него.

document.addEventListener("keydown", event => {
    if (
        event.ctrlKey ||
        event.altKey ||
        event.metaKey ||
        event.key.length !== 1
    ) {
        return;
    }

    const activeElement = document.activeElement;

    if (
        activeElement === input ||
        activeElement.isContentEditable ||
        activeElement.tagName === "INPUT" ||
        activeElement.tagName === "SELECT" ||
        activeElement.tagName === "BUTTON"
    ) {
        return;
    }

    if (editingMessage || input.disabled) return;

    input.focus();
    input.value += event.key;
    event.preventDefault();
});

async function initialize() {
    try {
        await loadConnections();
    } catch (error) {
        connection.disabled = true;
        newChatButton.disabled = true;
        sendButton.disabled = true;
        showStorageWarning(`Не удалось загрузить подключения: ${error.message}`);
    }
    try {
        loadState();
    } catch (error) {
        storageBlocked = true;
        showStorageWarning("Не удалось восстановить историю: " + error.message + ". Данные не перезаписаны.");
        setSendingState(false);
    }
}

initialize();