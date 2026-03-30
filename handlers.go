package main

import (
	"errors"
	"net/http"
	"unicode"

	"github.com/bytedance/gopkg/util/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func checkPasswordPair(password string, passwordConfirm string) PasswordStatus {
	if password != passwordConfirm {
		return PASSWORD_DIFFERENT
	}

	if len(password) < 8 {
		return PASSWORD_TOO_SHORT
	}

	var has_lower_letter, has_upper_letter, has_number bool

	for _, symbol := range password {
		switch {
		case unicode.IsLower(symbol):
			has_lower_letter = true
		case unicode.IsUpper(symbol):
			has_upper_letter = true
		case unicode.IsDigit(symbol):
			has_number = true
		}
	}

	if !(has_lower_letter && has_upper_letter && has_number) {
		return PASSWORD_TOO_WEAK
	}

	return PASSWORD_OK
}

func (h *AppHandler) handleSessionId(c *gin.Context) string {
	userCookieUuid, err := c.Cookie("session_id")

	if errors.Is(err, http.ErrNoCookie) {
		c.Redirect(http.StatusFound, "/")
	}

	userUuid, err := h.db_conn.GetIdByCookie(userCookieUuid)

	if err != nil {
		returnInternalServerError(c)
		return ""
	}

	if userUuid == "" {
		c.Redirect(http.StatusFound, "/login")
		return ""
	}

	return userUuid
}

func returnInternalServerError(c *gin.Context) {
	c.HTML(http.StatusInternalServerError, "error-page.html", gin.H{"css_file": "/css/error-page.css",
		"error":   "500 Internal Server Error",
		"comment": "У нас что-то сломалось. Мы не починим."})
}

func returnNotFoundError(c *gin.Context) {
	c.HTML(http.StatusNotFound, "error-page.html", gin.H{"css_file": "/css/error-page.css",
		"error":   "404 Not Found",
		"comment": "У нас нет такой страницы. Вы в этом виноваты."})
}

func (h *AppHandler) getMainPage(c *gin.Context) {
	c.HTML(http.StatusOK, "main-page.html", gin.H{"css_file": "/css/main-page.css"})
}

func (h *AppHandler) getPlusPage(c *gin.Context) {
	c.HTML(http.StatusOK, "plus.html", gin.H{"css_file": "/css/plus.css"})
}

func (h *AppHandler) getLoginPage(c *gin.Context) {
	c.HTML(http.StatusOK, "login.html", gin.H{"css_file": "/css/login.css"})
}

func (h *AppHandler) handlePostLogin(c *gin.Context) {
	var loginData UserLoginFormInput

	err := c.ShouldBind(&loginData)

	if err != nil {
		returnInternalServerError(c)
		logger.Error("Failed ShouldBind in handlePostLogin", err)
		return
	}

	userUuid, err := h.db_conn.GetIdByPasswordNickname(loginData.Nickname, loginData.Password) //

	if err != nil {
		returnInternalServerError(c)
		return
	}

	if userUuid == "" {
		c.HTML(http.StatusUnauthorized, "login.html", gin.H{"css_file": "/css/login.css", "errorMessage": "Неверный логин или пароль."})
		return
	}

	userCookieUuid := uuid.New().String()

	c.SetCookie("session_id", userCookieUuid, 3600, "/", "", false, false)
	err = h.db_conn.SetCookieForId(userCookieUuid, userUuid)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	c.Redirect(http.StatusFound, "/my-account")
	return

}

func (h *AppHandler) getCreateAccountPage(c *gin.Context) {
	c.HTML(http.StatusOK, "create-account.html", gin.H{"css_file": "/css/create-account.css"})
}

func (h *AppHandler) handleCreateAccount(c *gin.Context) {
	var registerData = UserRegisterFormInput{}

	err := c.ShouldBind(&registerData)

	if err != nil {
		returnInternalServerError(c)
		logger.Error("Failed ShouldBind in handleCreateAccount", err)
	}

	// проверки пароля
	// кто бы мог подумать что эта задачка на проверку пароль пользователя которая есть
	// в КАЖДОМ обучающем курсе будет полезна

	switch checkPasswordPair(registerData.Password, registerData.PasswordConfirm) {
	case PASSWORD_DIFFERENT:
		c.HTML(http.StatusBadRequest, "create-account.html", gin.H{"css_file": "/css/create-account.css",
			"errorMessage": "Введенные пароли не совпадают."})
		return
	case PASSWORD_TOO_SHORT:
		c.HTML(http.StatusBadRequest, "create-account.html", gin.H{"css_file": "/css/create-account.css",
			"errorMessage": "Пароль слишком короткий. Пользуйся приложением как нормальный человек, я тебя прошу."})
		return
	case PASSWORD_TOO_WEAK:
		c.HTML(http.StatusBadRequest, "create-account.html", gin.H{"css_file": "/css/create-account.css",
			"errorMessage": "Пароль не подходит по требованиям безопасности."})
		return
	}

	nicknameExists, emailExists, err := h.db_conn.EmailNicknameExists(registerData.Nickname, registerData.Email)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	// username enumerartion, все дела
	if nicknameExists {
		c.HTML(http.StatusBadRequest, "/create-account", gin.H{"css_file": "/css/create-account.css", "errorMessage": "Пользователь с таким логином уже существует."})
		return
	} else if emailExists {
		c.HTML(http.StatusBadRequest, "/create-account", gin.H{"css_file": "/css/create-account.css", "errorMessage": "Пользователь с таким email уже существует."})
		return
	}

	userCookieUuid := uuid.New().String()
	c.SetCookie("session_id", userCookieUuid, 3600*24, "/", "", false, false)

	_, err = h.db_conn.AddUser(&registerData, userCookieUuid)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	c.Redirect(http.StatusFound, "/my-account/")
}

func (h *AppHandler) getForgotPasswordPage(c *gin.Context) {
	c.HTML(http.StatusOK, "forgot-password.html", gin.H{"css_file": "/css/forgot-password.css"})
}

func (h *AppHandler) getMyAccountPage(c *gin.Context) {
	userUuid := h.handleSessionId(c)

	if userUuid == "" {
		return
	}

	userData, err := h.db_conn.GetFullIdUserData(userUuid)

	if err != nil {
		returnInternalServerError(c)
		return
	}
	c.HTML(http.StatusOK, "my-account.html",
		gin.H{"css_file": "/css/my-account.css", "User": userData})
}

func (h *AppHandler) getLogout(c *gin.Context) {
	userCookieUuid, err := c.Cookie("session_id")

	if errors.Is(err, http.ErrNoCookie) {
		c.Redirect(http.StatusFound, "/")
	}

	if err != nil {
		logger.Error("Failed to get c.Cookie in getLogout", err)
		returnInternalServerError(c)
		return
	}

	err = h.db_conn.DeleteCookie(userCookieUuid)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	c.Redirect(http.StatusFound, "/")
}

func (h *AppHandler) handleUserDataChange(c *gin.Context) {
	userCookieUuid, err := c.Cookie("session_id")

	if errors.Is(err, http.ErrNoCookie) {
		c.Redirect(http.StatusFound, "/")
	}

	userUuid, err := h.db_conn.GetIdByCookie(userCookieUuid)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	if userUuid == "" {
		c.Redirect(http.StatusFound, "/")
	}

	userMainData, err := h.db_conn.GetFullIdUserData(userUuid)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	if userMainData.Nickname == "" {
		c.Redirect(http.StatusFound, "/")
		return
	}

	operation_type := c.PostForm("operation")

	switch operation_type {
	case "password":
		var userChangePassword UserChangePasswordForm
		err := c.ShouldBind(&userChangePassword)

		if err != nil {
			logger.Error("Failed ShouldBind in handleUserDataChange", err)
			returnInternalServerError(c)
			return
		}

		switch checkPasswordPair(userChangePassword.NewPassword, userChangePassword.ConfirmPassword) {
		case PASSWORD_DIFFERENT:
			c.HTML(http.StatusBadRequest, "my-account.html", gin.H{"css_file": "/css/my-account.css",
				"passwordError": "Введенные пароли не совпадают.", "User": userMainData})
			return
		case PASSWORD_TOO_SHORT:
			c.HTML(http.StatusBadRequest, "my-account.html", gin.H{"css_file": "/css/my-account.css",
				"passwordError": "Пароль слишком короткий. Пользуйся приложением как нормальный человек, я тебя прошу.", "User": userMainData})
			return
		case PASSWORD_TOO_WEAK:
			c.HTML(http.StatusBadRequest, "my-account.html", gin.H{"css_file": "/css/my-account.css",
				"passwordError": "Пароль не подходит по требованиям безопасности.", "User": userMainData})
			return
		}

		passwordChangeSuccess, err := h.db_conn.ChangePassword(userUuid,
			userChangePassword.NewPassword,
			userChangePassword.CurrentPassword)

		if !passwordChangeSuccess {
			c.HTML(http.StatusBadRequest, "my-account.html", gin.H{"css_file": "/css/my-account.css",
				"errorPassword": "Вы ввели неправильный текущий пароль.", "User": userMainData})
			return
		}

		c.HTML(http.StatusOK, "my-account.html", gin.H{"css_file": "/css/my-account.css",
			"successMessage": "Пароль успешно изменен.", "User": userMainData})
		return
	case "email":
		newEmail := c.PostForm("email")

		success, err := h.db_conn.ChangeEmail(userUuid, newEmail)

		if err != nil {
			returnInternalServerError(c)
			return
		}

		if !success {
			c.HTML(http.StatusOK, "my-account.html", gin.H{"css_file": "/css/my-account.css",
				"emailError": "Такая почта уже существует.",
				"User":       userMainData})
		}

		userMainData.Email = newEmail

		c.HTML(http.StatusOK, "my-account.html", gin.H{"css_file": "/css/my-account.css",
			"successMessage": "Почта успешно изменена",
			"User":           userMainData})
	default:
		c.Status(http.StatusNoContent)
	}
}

func (h *AppHandler) getSettingsPage(c *gin.Context) {
	userUuid := h.handleSessionId(c)

	userData, err := h.db_conn.GetFullIdUserData(userUuid)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	tgChannelData, err := h.db_conn.GetChannelData(userData.ChannelId)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	if tgChannelData.Id == 0 {
		c.HTML(http.StatusOK, "settings.html", gin.H{"css_file": "/css/settings.css"})
		return
	}

	c.HTML(http.StatusOK, "settings.html", gin.H{"css_file": "/css/settings.css", "channelNmae": tgChannelData.Name})
	return

}

func (h *AppHandler) handleUserSettingsPage(c *gin.Context) {
	userUuid := h.handleSessionId(c)

	userData, err := h.db_conn.GetFullIdUserData(userUuid)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	newChannelLink := c.PostForm("newChannel")

	success, err := h.db_conn.ChangeOrAddTgChannel(userData.ChannelId, newChannelLink, userUuid)

	if err != nil {
		returnInternalServerError(c)
		return
	}

	if !success {
		c.HTML(http.StatusOK, "settings.html", gin.H{"css_file": "/css/settings.css", "changeTgError": "Введенного Вами Telergam канала не существует."})
		return
	} else {
		c.HTML(http.StatusOK, "settings.html", gin.H{"css_file": "/css/settings.css", "successMessage": "Telegram канал успешно изменен!"})
		return
	}
}
