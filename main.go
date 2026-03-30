package main

import (
	"context"
	"database/sql"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/patrickmn/go-cache"
	"github.com/redis/go-redis/v9"
)

func main() {
	const MAX_DB_CONNECTIONS = 20

	const MAX_REDIS_CONNECTIONS = 20
	const REDIS_COOKIE_TTL = time.Duration(15 * time.Minute)
	const REDIS_USER_DATA_TTL = time.Duration(15 * time.Minute)
	const REDIS_POST_DATA_TTL = time.Duration(15 * time.Minute)
	const REDIS_CHANNEL_DATA_TTL = time.Duration(15 * time.Minute)

	const CACHE_COOKIES_TTL = time.Duration(1 * time.Minute)
	const CACHE_USER_DATA_TTL = time.Duration(1 * time.Minute)
	const CACHE_POST_DATA_TTL = time.Duration(1 * time.Minute)
	const CACHE_CHANNEL_DATA_TTL = time.Duration(1 * time.Minute)
	const CACHE_CLEANUP_INTERVAL = time.Duration(30 * time.Second)

	postgres_pass := os.Getenv("postgres_pass")
	// соединения postgres
	dsn := "postgres://postgres:" + postgres_pass + "@localhost:5432/tgagregator"
	db_conn, err := sql.Open("postgres", dsn)

	if err != nil {
		panic(err)
	}

	redis_pass := os.Getenv("redis_pass")
	// соединения redis для куки
	red_opt := redis.Options{Password: redis_pass, Username: "default", Addr: "localhost:6379", DB: 0, MaxActiveConns: MAX_REDIS_CONNECTIONS}
	red_conn := redis.NewClient(&red_opt)

	dataManager := DataManager{ctx: context.Background(),
		inMemory:             cache.New(CACHE_COOKIES_TTL, CACHE_CLEANUP_INTERVAL),
		ttlCookieMemory:      CACHE_COOKIES_TTL,
		ttlUserDataMemory:    CACHE_USER_DATA_TTL,
		ttlPostDataMemory:    CACHE_POST_DATA_TTL,
		ttlChannelDataMemory: CACHE_CHANNEL_DATA_TTL,
		redConn:              red_conn,
		ttlCookieRed:         REDIS_COOKIE_TTL,
		ttlUserDataRed:       REDIS_USER_DATA_TTL,
		ttlPostDataRed:       REDIS_POST_DATA_TTL,
		ttlChannelDataRed:    REDIS_CHANNEL_DATA_TTL,
		dbConn:               db_conn}

	handler := AppHandler{db_conn: dataManager}

	router := gin.Default()
	router.LoadHTMLGlob("templates/**/*")
	router.Static("/css", "./css")

	router.GET("/", handler.getMainPage)
	router.GET("/plus", handler.getPlusPage)

	router.GET("/my-account", handler.getMyAccountPage)
	router.POST("/my-account", handler.handleUserDataChange)

	router.GET("/login", handler.getLoginPage)
	router.POST("/login", handler.handlePostLogin)

	router.GET("/create-account", handler.getCreateAccountPage)
	router.POST("/create-account", handler.handleCreateAccount)

	router.GET("/forgot-password", handler.getForgotPasswordPage)

	router.GET("/logout", handler.getLogout)

	router.GET("/settings", handler.getSettingsPage)

	router.Run(":8081")
}
