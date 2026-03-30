package main

import (
	"context"
	"database/sql"
	"time"

	"github.com/patrickmn/go-cache"
	"github.com/redis/go-redis/v9"
)

type DataManager struct {
	ctx context.Context

	inMemory             *cache.Cache
	ttlCookieMemory      time.Duration
	ttlUserDataMemory    time.Duration
	ttlPostDataMemory    time.Duration
	ttlChannelDataMemory time.Duration
	ttlIpMemory          time.Duration

	redConn           *redis.Client
	ttlCookieRed      time.Duration
	ttlUserDataRed    time.Duration
	ttlPostDataRed    time.Duration
	ttlChannelDataRed time.Duration
	ttlIpRed          time.Duration

	dbConn *sql.DB
}

type UserMainData struct {
	Id         string `redis:"Id"`
	FirstName  string `redis:"FirstName"`
	SecondName string `redis:"SecondName"`
	Nickname   string `redis:"Nickname"`
	ChannelId  int    `redis:"ChannelId"`
	Premium    bool   `redis:"Premium"`
	Email      string `redis:"Email"`
}

type PostData struct {
	Id             int       `redis:"id"`
	ChannelId      int       `redis:"channel_id"`
	Text           string    `redis:"text"`
	ImagesLink     string    `redis:"images_link"`
	ExpirationDate time.Time `redis:"expiration_date"`
	EventType      string    `redis:"event_type"`
	Date           time.Time `redis:"date"`
	Time           time.Time `redis:"time"`
}

type ChannelData struct {
	Id               int    `redis:"id"`
	Name             string `redis:"name"`
	Link             string `redis:"link"`
	PotentialViewers int    `redis:"potential_viewers"`
	Is_primary       bool   `redis:"is_primary"`
}

type AppHandler struct {
	db_conn DataManager // вообще все вынес в cache.go
}

type UserLoginFormInput struct {
	Nickname string `form:"username"`
	Password string `form:"password"`
}

type UserRegisterFormInput struct {
	Nickname        string `form:"username"`
	Name            string `form:"name"`
	SecondName      string `form:"surname"`
	Email           string `form:"email"`
	Password        string `form:"password"`
	PasswordConfirm string `form:"password_confirm"`
}

type UserChangePasswordForm struct {
	CurrentPassword string `form:"currentPassword"`
	NewPassword     string `form:"newPassword"`
	ConfirmPassword string `form:"confirmPassword"`
}

type PasswordStatus int

const (
	PASSWORD_OK PasswordStatus = iota
	PASSWORD_DIFFERENT
	PASSWORD_TOO_SHORT
	PASSWORD_TOO_WEAK
)
