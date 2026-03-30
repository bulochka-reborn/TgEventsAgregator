package main

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/gopkg/util/logger"
	"github.com/redis/go-redis/v9"
)

// если так подумать, то нам быстро нужны только: юзернейм; все основные данные для /my-profile и сhannel_id

func (ch *DataManager) GetIdByPasswordNickname(nickname string, password string) (string, error) {
	passwordHashed := sha256.Sum256([]byte(password))

	var userUuid string

	err := ch.dbConn.QueryRow("SELECT id FROM users WHERE Nickname = $1 AND password_hash = $2", nickname, passwordHashed[:]).Scan(&userUuid)

	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		logger.Error("Failed QueryRow in PasswordNicknameExists: ", err)
		return "", err
	}

	return userUuid, nil
}

func (ch *DataManager) EmailNicknameExists(nickname string, email string) (bool, bool, error) {
	var nicknameExists, emailExists bool

	err := ch.dbConn.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE Nickname = $1), EXISTS(SELECT 1 FROM users WHERE Email = $2)", nickname, email).Scan(&nicknameExists, &emailExists)

	if err != nil {
		logger.Error("Failed QueryRow in EmailNicknameExists: ", err)
		return false, false, err
	}

	return nicknameExists, emailExists, nil
}

func (ch *DataManager) GetIdByCookie(cookie string) (string, error) {
	prefixedCookie := "uId_" + cookie

	val, exists := ch.inMemory.Get(prefixedCookie)

	if exists {
		return val.(string), nil
	}

	id, err := ch.redConn.Get(ch.ctx, prefixedCookie).Result()

	if err == nil {
		ch.inMemory.Set(prefixedCookie, id, ch.ttlCookieMemory)
		ch.redConn.Expire(ch.ctx, prefixedCookie, ch.ttlCookieMemory)

		return id, nil
	}

	if !errors.Is(err, redis.Nil) {
		logger.Error("Failed Get in GetIdByCookie: ", err)
	}

	err = ch.dbConn.QueryRow("SELECT user_id FROM cookies WHERE cookie = $1", cookie).Scan(&id)

	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		logger.Error("Failed QueryRow in GetIdByCookie: ", err)
	}

	err = ch.redConn.Set(ch.ctx, prefixedCookie, id, ch.ttlCookieRed).Err()

	if err != nil {
		logger.Error("Failed Set in GetIdByCookie: ", err)
	}

	ch.inMemory.Set(prefixedCookie, id, ch.ttlCookieMemory)

	return id, nil
}

func (ch *DataManager) SetCookieForId(cookie string, id string) error {
	err := ch.dbConn.QueryRow("INSERT INTO cookies (user_id, cookie) VALUES ($1, $2)", id, cookie).Err()

	if err != nil {
		logger.Error("Failed QueryRow in setCookieForId: ", err)

		return err
	}

	prefixedCookie := "uId_" + cookie

	err = ch.redConn.Set(ch.ctx, prefixedCookie, id, ch.ttlCookieRed).Err()

	if err != nil {
		logger.Error("Failed Set in setCookieForId: ", err)
	}

	ch.inMemory.Set(prefixedCookie, id, ch.ttlCookieMemory)

	return nil
}

func (ch *DataManager) AddUser(registerData *UserRegisterFormInput, cookie string) (string, error) {
	passwordHashed := sha256.Sum256([]byte(registerData.Password))
	var userUuid string

	err := ch.dbConn.QueryRow("INSERT INTO users (first_name, second_name, password_hash, Nickname, Email) VALUES ($1, $2, $3, $4, $5) RETURNING Id",
		registerData.Name, registerData.SecondName, passwordHashed[:], registerData.Nickname, registerData.Email).Scan(&userUuid)

	if err != nil {
		logger.Error("Failed QueryRow (users) in AddUser: ", err)
		return "", err
	}

	err = ch.SetCookieForId(cookie, userUuid)

	if err != nil {
		return "", err
	}

	prefixedUuid := "uData_" + userUuid

	userMainData := UserMainData{Id: userUuid,
		FirstName:  registerData.Name,
		SecondName: registerData.SecondName,
		Nickname:   registerData.Nickname,
		Premium:    false,
		Email:      registerData.Email}

	ch.inMemory.Set(prefixedUuid, userMainData, ch.ttlUserDataMemory)

	err = ch.redConn.HSet(ch.ctx, prefixedUuid, userMainData).Err()

	if err != nil {
		logger.Error("Failed HSet in AddUser: ", err)
	} else {
		err = ch.redConn.Expire(ch.ctx, prefixedUuid, ch.ttlUserDataRed).Err()
	}

	return userUuid, nil
}

func (ch *DataManager) GetFullIdUserData(userUuid string) (UserMainData, error) {
	prefixedUuid := "uData_" + userUuid

	value, _ := ch.inMemory.Get(prefixedUuid) //TODO: сделать обновление таймера каждый раз при доступе

	if value != nil {
		return value.(UserMainData), nil
	}

	var userData UserMainData

	err := ch.redConn.HGetAll(ch.ctx, prefixedUuid).Scan(&userData)

	if err != nil && !errors.Is(err, redis.Nil) {
		logger.Error("Failed getting Nickname from Redis in GetFullCookieUser", err)
	} else if !errors.Is(err, redis.Nil) {
		ch.inMemory.Set(prefixedUuid, userData, ch.ttlUserDataMemory)

		ch.redConn.Expire(ch.ctx, prefixedUuid, ch.ttlUserDataRed)

		return userData, nil
	}

	// db

	err = ch.dbConn.QueryRow("SELECT id, first_name, second_name, COALESCE(channel_id, 0), Premium, Nickname, Email FROM users WHERE id = $1", userUuid).Scan(
		&userData.Id, &userData.FirstName, &userData.SecondName, &userData.ChannelId, &userData.Premium, &userData.Nickname, &userData.Email)

	if errors.Is(err, sql.ErrNoRows) {
		return userData, nil
	}

	if err != nil {
		logger.Error("Failed getting Nickname from database in GetFullCookieUser", err)
		return userData, err
	}

	ch.inMemory.Set(prefixedUuid, userData, ch.ttlUserDataMemory)

	err = ch.redConn.HSet(ch.ctx, prefixedUuid, userData).Err()

	if err != nil {
		logger.Error("Failed HSet in GetFullIdUserData: ", err)
	} else {
		ch.redConn.Expire(ch.ctx, prefixedUuid, ch.ttlUserDataRed)
	}

	return userData, nil
}

func (ch *DataManager) DeleteCookie(cookie string) error {
	prefixed_cookie := "uId_" + cookie

	ch.inMemory.Delete(prefixed_cookie)

	err := ch.redConn.Del(ch.ctx, prefixed_cookie).Err()

	if err != nil {
		logger.Error("Failed Del in DeleteCookie: ", err)
	}

	_, err = ch.dbConn.Exec("DELETE FROM cookies WHERE cookie = $1", cookie)

	if err != nil {
		logger.Error("Failed Exec in DeleteCookie: ", err)
		return err
	}

	return nil
}

func (ch *DataManager) ChangePassword(userUuid string, password string, previousPassword string) (bool, error) {
	passwordHashed := sha256.Sum256([]byte(password))
	prevPasswordHashed := sha256.Sum256([]byte(previousPassword))

	// один запрос на проверку подходящести пароля и его замену. наоптимизировал полные штаны SQL
	result, err := ch.dbConn.Exec("UPDATE users SET password_hash = $1 WHERE id = $2 AND password_hash = $3", passwordHashed[:], userUuid, prevPasswordHashed[:])

	if err != nil {
		logger.Error("Failed Exec in ChangePasswordByCookieAndPassword: ", err)
		return false, err
	}

	numRows, err := result.RowsAffected()

	if err != nil {
		logger.Error("Failed RowsAffected in ChangePasswordByCookieAndPassword: ", err)
	}

	return numRows > 0, nil
}

func (ch *DataManager) ChangeEmail(userUuid string, email string) (bool, error) {
	var result bool

	err := ch.dbConn.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE email = $1)", email).Scan(&result)

	if err != nil {
		logger.Error("Failed QueryRow in ChangeEmail: ", err)
	}

	if result {
		return false, nil
	}

	_, err = ch.dbConn.Exec("UPDATE users SET email = $1 WHERE id = $2 ON CONFLICT (id) DO NOTHING", email, userUuid)

	if err != nil {
		logger.Error("Failed Exec in ChangeEmailByCookie", err)
		return false, err
	}

	// обновляем кэщ

	prefixedUuid := "uData_" + userUuid

	value, exists := ch.inMemory.Get(prefixedUuid)
	if exists {
		userCachedData := value.(UserMainData)
		userCachedData.Email = email
		ch.inMemory.Replace(prefixedUuid, userCachedData, ch.ttlUserDataMemory)
	}

	var redisEmail string

	err = ch.redConn.HGet(ch.ctx, prefixedUuid, "Email").Scan(&redisEmail)

	if redisEmail != "" {
		ch.redConn.HSet(ch.ctx, prefixedUuid, "Email", email)
		ch.redConn.Expire(ch.ctx, prefixedUuid, ch.ttlUserDataRed)
	}
	return true, nil
}

func (ch *DataManager) ChangeOrAddTgChannel(prevChannelId int, newChannelLink string, userUuid string) (bool, error) {
	newChannelLink = strings.Replace(newChannelLink, "@", "t.me/", -1)

	tx, err := ch.dbConn.Begin()

	if err != nil {
		return false, err
	}

	if prevChannelId != 0 {
		_, err = tx.Exec("UPDATE channels SET potential_viewers = potential_viewers - 1 WHERE EXISTS (SELECT 1 FROM related_channels WHERE link_to_id = id AND link_from_id = $1)", prevChannelId)
		_, err = tx.Exec("UPDATE channels SET users_primary = users_primary -1 WHERE id = $1", prevChannelId)

		if err != nil {
			tx.Rollback()
			logger.Error("Failed Exec(update) in ChangeTgChannel: ", err)
			return false, err
		}
	}

	var possibleNewChannelId, newChannelId int

	err = tx.QueryRow("SELECT id FROM channels WHERE link = $1", newChannelLink).Scan(&possibleNewChannelId)

	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		logger.Error("Failed Exec(select) in ChangeTgChannel: ", err)
		return false, err
	}

	if errors.Is(err, sql.ErrNoRows) {
		dataToParsers := map[string]interface{}{
			"ChannelId":   "",
			"channelLink": newChannelLink,
			"action":      "grabIdAndTitle",
		}

		msgId, err := ch.redConn.XAdd(ch.ctx, &redis.XAddArgs{Stream: "parsersStream", Values: dataToParsers}).Result()

		if err != nil {
			tx.Rollback()
			logger.Error("Failed XAdd in ChangeTgChannel: ", err)
			return false, err
		}

		newChannelIdResult, err := ch.redConn.BLPop(ch.ctx, 5*time.Second, msgId).Result()

		if err != nil {
			tx.Rollback()
			logger.Error("Failed BLPop(id) in ChangeTgChannel: ", err)
			return false, err
		}

		newChannelId, err = strconv.Atoi(newChannelIdResult[1])

		if newChannelId == 0 {
			tx.Rollback()
			logger.Warn("Non-existent Telegram link was passend to ChangeOrAddTgChannel: ", newChannelLink)
			return false, nil
		}

		newChannelNameResult, err := ch.redConn.BLPop(ch.ctx, 5*time.Second, msgId).Result()

		if err != nil {
			tx.Rollback()
			logger.Error("Failed BLPop(name) in ChangeTgChannel: ", err)
			return false, err
		}

		newChannelName, err := strconv.Atoi(newChannelNameResult[1])

		_, err = tx.Exec("INSERT INTO channels (id, name, link) VALUES ($1, $2, $3)", newChannelId, newChannelName, newChannelLink)

		if err != nil {
			tx.Rollback()
			logger.Error("Failed Exec(insert) in ChangeTgChannel: ", err)
			return false, err
		}

	} else if err != nil {
		tx.Rollback()
		logger.Error("Failed QueryRow(select) in ChangeTgChannel: ", err)
		return false, err
	} else {
		newChannelId = possibleNewChannelId
		_, err = tx.Exec("UPDATE channels SET users_primary = users_primary + 1 WHERE id = $1", newChannelId)

		if err != nil {
			tx.Rollback()
			logger.Error("Failed Exec(update) in ChangeTgChannel: ", err)
			return false, err
		}
	}

	_, err = tx.Exec("UPDATE users SET channel_id = $1 WHERE id = $2", newChannelId, userUuid)

	if err != nil {
		tx.Rollback()
		logger.Error("Failed Exec(Update) in ChangeTgChannel: ", err)
		return false, err
	}
	err = tx.Commit()

	if err != nil {
		logger.Error("Failed Commit in ChangeTgChannel: ", err)
		return false, err
	}

	return true, nil
}

func (ch *DataManager) GetFullPostData(postId int) (PostData, error) {
	var postData = PostData{Id: postId}
	prefixedId := "pData_" + strconv.Itoa(postId)

	value, _ := ch.inMemory.Get(prefixedId)
	if value != nil {
		return value.(PostData), nil
	}

	err := ch.redConn.HGetAll(ch.ctx, prefixedId).Scan(&postData)

	if err != nil && !errors.Is(err, redis.Nil) {
		logger.Error("Failed HGetAll in GetChannelData: ", err)
	} else if !errors.Is(err, redis.Nil) {
		ch.inMemory.Set(prefixedId, postData, ch.ttlPostDataMemory)

		ch.redConn.Expire(ch.ctx, prefixedId, ch.ttlPostDataRed)

		return postData, nil
	}

	err = ch.dbConn.QueryRow("SELECT channel_id, text, images_link, expiration_date, event_type, date, time FROM posts WHERE id = $1", postId).Scan(
		&postData.ChannelId, &postData.Text, &postData.ImagesLink, &postData.ExpirationDate, &postData.EventType, &postData.Date, &postData.Time)

	if errors.Is(err, sql.ErrNoRows) {
		return postData, nil
	}

	if err != nil {
		logger.Error("Failed QueryRow in GetFullPostData", err)
		return postData, err
	}

	ch.inMemory.Set(prefixedId, postData, ch.ttlPostDataMemory)

	err = ch.redConn.HSet(ch.ctx, prefixedId, postData).Err()
	if err == nil {
		ch.redConn.Expire(ch.ctx, prefixedId, ch.ttlPostDataRed)
	} else {
		logger.Error("Failed HSet in GetFullPostData: ", err)
	}

	return postData, nil
}

func (ch *DataManager) GetChannelData(channelId int) (ChannelData, error) {
	prefixedId := "cData_" + strconv.Itoa(channelId)

	val, exists := ch.inMemory.Get(prefixedId)

	if exists {
		return val.(ChannelData), nil
	}

	var channelData ChannelData

	err := ch.redConn.HGetAll(ch.ctx, prefixedId).Scan(&channelData)

	if err != nil && !errors.Is(err, redis.Nil) {
		logger.Error("Failed HGetAll in GetChannelData: ", err)
	} else if !errors.Is(err, redis.Nil) {
		ch.inMemory.Set(prefixedId, channelData, ch.ttlChannelDataMemory)

		ch.redConn.Expire(ch.ctx, prefixedId, ch.ttlChannelDataRed)

		return channelData, nil
	}

	err = ch.dbConn.QueryRow("SELECT id, name, link, potential_viewers FROM channels WHERE id = $1", channelId).Scan(
		&channelData.Id, &channelData.Name, &channelData.Link)

	if errors.Is(err, sql.ErrNoRows) {
		return channelData, nil
	} else if err != nil {
		logger.Error("Failed QueryRow in GetChannelData: ", err)
		return channelData, err
	}

	ch.inMemory.Set(prefixedId, channelData, ch.ttlChannelDataMemory)

	err = ch.redConn.HSet(ch.ctx, prefixedId, channelData).Err()

	if err != nil {
		logger.Error("Failed HSet in GetChannelData: ", err)
	} else {
		ch.redConn.Expire(ch.ctx, prefixedId, ch.ttlChannelDataRed)
	}

	return channelData, nil
}
