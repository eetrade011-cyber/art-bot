package main

import (
	"database/sql"
	"log"
	"os"
	"time"

	tb "gopkg.in/telebot.v3"
	_ "modernc.org/sqlite"
)

const CLIENT_ID int64 = 5294742125
const CARD_NUMBER = "2200 7021 0030 7375"

var db *sql.DB

// Инициализация базы данных
func initDB() {
	var err error
	db, err = sql.Open("sqlite", "bot_data.db")
	if err != nil {
		log.Fatal(err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS message_links (
		client_msg_id INTEGER PRIMARY KEY, 
		user_id INTEGER, 
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		log.Fatal(err)
	}
	log.Println("✅ База данных инициализирована.")
}

// Автоудаление записей старше 7 дней
func startCleanupRoutine() {
	ticker := time.NewTicker(24 * time.Hour)
	go func() {
		for range ticker.C {
			result, err := db.Exec("DELETE FROM message_links WHERE created_at < datetime('now', '-7 days')")
			if err != nil {
				log.Printf("❌ Ошибка очистки БД: %v", err)
				continue
			}
			rows, _ := result.RowsAffected()
			if rows > 0 {
				log.Printf("🗑️ Удалено %d старых записей из БД.", rows)
			}
		}
	}()
	log.Println("⏰ Запущена автоочистка старых записей (каждые 24ч).")
}

func main() {
	initDB()
	startCleanupRoutine()

	token := os.Getenv("BOT_TOKEN")
	if token == "" {
		log.Fatal("❌ BOT_TOKEN не задан в переменных окружения!")
	}

	// Webhook для Railway
	webhookURL := os.Getenv("RAILWAY_PUBLIC_DOMAIN")
	port := os.Getenv("PORT")
	if webhookURL == "" || port == "" {
		log.Fatal("❌ RAILWAY_PUBLIC_DOMAIN или PORT не найдены.")
	}
	fullWebhookURL := "https://" + webhookURL + "/webhook"

	pref := tb.Settings{
		Token: token,
		Poller: &tb.Webhook{
			Listen: "0.0.0.0:" + port,
			Endpoint: &tb.WebhookEndpoint{
				PublicURL: fullWebhookURL,
			},
		},
	}

	b, err := tb.NewBot(pref)
	if err != nil {
		log.Fatal(err)
	}

	// --- Главное меню ---
	menu := &tb.ReplyMarkup{}
	btnOrder := menu.Text("🎨 Заказать арт")
	btnPrice := menu.Text("💰 Прайс")
	btnContact := menu.Text("💬 Связаться с художником")
	btnInfo := menu.Text("❓ Информация")
	menu.Reply(
		menu.Row(btnOrder),
		menu.Row(btnPrice),
		menu.Row(btnContact),
		menu.Row(btnInfo),
	)

	// --- Обработчики кнопок ---

	b.Handle("/start", func(c tb.Context) error {
		return c.Send("🌸 Добро пожаловать в мастерскую!\n\n💰 Цены — в кнопке «Прайс».\n⭐ Отзывы — https://t.me/choso_otziv_jjj.\n✍️ Для заказа или вопросов выберите действие:", menu)
	})

	b.Handle(&btnOrder, func(c tb.Context) error {
		text := "🎨 <b>Оформление заказа:</b>\n\n" +
			"- Фотография персонажа(ей) + поза или описать идею ее\n" +
		    "- Если есть сразу предметы/животных прописать\n" +
		    "- фон тоже описываем, если просто белый фон - говорим\n" +
		    "- говорим какое освещение или другие детали нужно сделать\n" +
		    "ОПЛАТА ПОСЛЕ СКЕТЧА!\n\n"+
			"💳 <b>Реквизиты:</b>\n" +
			"Карта: <code>" + CARD_NUMBER + "</code>\n" +
			"Банк: T-Банк\n\n" +
			"📸 <b>Что делать дальше:</b>\n" +
			"Пришлите все материалы для скетча. После получения скетча(если все устраивает) - переводите оплату за арт и скидываете скриншот в бота."
		return c.Send(text, tb.ModeHTML)
	})

	b.Handle(&btnPrice, func(c tb.Context) error {
		text := "💰 <b>ПРАЙС-ЛИСТ:</b>\n\n" +
			"<b>Персонажи:</b>\n" +
			"• 1–2 персонажа — 200 ₽\n" +
			"• 3–4 персонажа — 250 ₽\n" +
			"• 5–7 персонажей — 300 ₽\n" +
			"• От 8 персонажей — 100 ₽ / шт.\n\n" +
			"<b>Стиль ЧИБИ (от 8 перс.):</b>\n" +
			"• 50 ₽ / персонаж\n\n" +
			"<b>Дополнения:</b>\n" +
			"• Предметы, животные — +50 ₽\n" +
			"• Любой фон — +50 ₽\n" +
			"• Белый фон (без фона) — бесплатно ✅"
		return c.Send(text, tb.ModeHTML)
	})

	b.Handle(&btnContact, func(c tb.Context) error {
		return c.Send("✍️ Напишите ваш вопрос или прикрепите референсы.")
	})

	b.Handle(&btnInfo, func(c tb.Context) error {
		text := "ℹ️ <b>Полезная информация:</b>\n\n" +
			"• Сроки выполнения: 7 дней.\n" +
			"• Перерисовка после готового лайна — доплата 100 рублей."
		return c.Send(text, tb.ModeHTML)
	})

	// --- Логика Посредника с БД ---

	// 1. Пересылка ФОТО (и от пользователя, и от клиента)
	b.Handle(tb.OnPhoto, func(c tb.Context) error {
		senderID := c.Sender().ID
		photo := c.Message().Photo

		// СЦЕНАРИЙ А: Клиент отвечает фото через Reply
		if senderID == CLIENT_ID {
			if c.Message().ReplyTo != nil {
				replyMsgID := c.Message().ReplyTo.ID

				var targetUserID int64
				err := db.QueryRow("SELECT user_id FROM message_links WHERE client_msg_id = ?", replyMsgID).Scan(&targetUserID)

				if err == nil {
					log.Printf("✅ Отправка фото пользователю ID: %d", targetUserID)
					b.Send(&tb.User{ID: targetUserID}, photo)
					db.Exec("DELETE FROM message_links WHERE client_msg_id = ?", replyMsgID)
					return c.Send("📸 Фото отправлено пользователю.")
				} else {
					log.Printf("⚠️ Связь не найдена для фото MsgID: %d", replyMsgID)
					return c.Send("⚠️ Не удалось определить получателя. Сообщение может быть устаревшим.")
				}
			}
			return nil
		}

		// СЦЕНАРИЙ Б: Пользователь шлёт фото (скриншот)
		sentMsg, err := b.Send(&tb.User{ID: CLIENT_ID}, photo)
		if err != nil {
			log.Printf("Ошибка отправки фото клиенту: %v", err)
			return nil
		}

		db.Exec("INSERT OR REPLACE INTO message_links (client_msg_id, user_id) VALUES (?, ?)", sentMsg.ID, senderID)
		return c.Send("✅ Скриншот передан художнику!")
	})

	// 2. ЕДИНЫЙ обработчик ТЕКСТА
	b.Handle(tb.OnText, func(c tb.Context) error {
		senderID := c.Sender().ID
		text := c.Text()

		// СЦЕНАРИЙ А: Пишет КЛИЕНТ (Художник)
		if senderID == CLIENT_ID {
			if c.Message().ReplyTo != nil {
				replyMsgID := c.Message().ReplyTo.ID

				var targetUserID int64
				err := db.QueryRow("SELECT user_id FROM message_links WHERE client_msg_id = ?", replyMsgID).Scan(&targetUserID)

				if err == nil {
					log.Printf("✅ Найден пользователь ID: %d в БД", targetUserID)
					b.Send(&tb.User{ID: targetUserID}, text)
					db.Exec("DELETE FROM message_links WHERE client_msg_id = ?", replyMsgID)
					return c.Send("✉️ Ответ отправлен пользователю.")
				} else {
					log.Printf("⚠️ Связь не найдена в БД для MsgID: %d", replyMsgID)
					return c.Send("⚠️ Не удалось определить получателя. Сообщение может быть устаревшим.")
				}
			}
			return nil
		}

		// СЦЕНАРИЙ Б: Пишет ПОЛЬЗОВАТЕЛЬ
		if text == "🎨 Заказать арт" || text == "💰 Прайс" || text == "💬 Связаться с художником" || text == "❓ Информация" {
			return nil
		}

		msg := "📨 <b>От:</b> " + c.Sender().Username + "\n\n" + text
		sentMsg, err := b.Send(&tb.User{ID: CLIENT_ID}, msg, tb.ModeHTML)
		if err != nil {
			log.Printf("Ошибка отправки текста: %v", err)
			return nil
		}

		db.Exec("INSERT OR REPLACE INTO message_links (client_msg_id, user_id) VALUES (?, ?)", sentMsg.ID, senderID)
		return c.Send("✅ Сообщение доставлено художнику!")
	})

	log.Printf("🚀 Бот запущен с Webhook: %s", fullWebhookURL)
	b.Start()
}
