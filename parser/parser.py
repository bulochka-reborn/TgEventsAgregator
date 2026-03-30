import datetime
import re
from typing import Union
import logging

import telethon
import telethon.sync
import telethon.sync
from telethon.tl.functions.channels import JoinChannelRequest

from classificatoranddateextractor import ClassificatorAndDateExtractor


class MessageForDatabase:
    def __init__(self, id: int, chat_id: int, text: str, event_type: str, expiration_date: datetime.datetime, date: datetime.date, time: datetime.time, imageLinks: list[str]=None):
        self.id = id
        self.chat_id = chat_id
        self.text = text
        self.imageLinks = imageLinks
        self.date = date
        self.time = time
        self.event_type = event_type
        self.expiration_date = expiration_date


class ChannelForDatabase:
    def __init__(self, id: int, name: str, link: str):
        self.id = id
        self.name = name
        self.link = link


class Parser:
    def __init__(self, client: telethon.TelegramClient, classificator: ClassificatorAndDateExtractor, subscribed: list=[]):
        self.client = client
        self.subscribed = subscribed
        self.classificator = classificator
        self.subscribed = subscribed
        print("finished init")


    def checkEvent(self, message: telethon.types.Message) -> Union[None, MessageForDatabase]:
        if not message.text:
            return None

        # смотрим, есть ли признаки того, что это сообщение содержит событие
        # можно прогонять каждое через нейронку, но это выше риск закинуть обычное сообщение

        # все события объединяют наличие даты, времени и места. их искать и будем

        text_cleared = message.text.replace("*", "").replace("_", "").replace("~", "")  # не то чтобы меня волнует то, что я могу задеть не только markdown

        classification_result = self.classificator.classify(text_cleared)

        if classification_result is not None:
            date_and_time = self.classificator.extract(text_cleared)

            if date_and_time is not None:
                date, time = date_and_time

                if time is None:
                    timestamp = datetime.datetime.combine(date, datetime.time.min)
                else:
                    timestamp = datetime.datetime.combine(date, time)
            else:
                date, time = None, None
                timestamp = datetime.datetime.now() + datetime.timedelta(days=3)

            return MessageForDatabase(message.id, message.chat.id, text_cleared, classification_result, timestamp, date, time)

        return None


    def checkLinks(self, message: telethon.types.Message) -> list[str]:
        links = []

        tg_links_from_message = re.findall(r"(t.me/[a-zA-z0-9]+|@[a-zA-z0-9]+)\b", message.text)  # никто не пишет другие виды ссылок энивей
        tg_links_from_message = list(
            map(lambda string: string.replace("@", "t.me/"), tg_links_from_message))  # люблю единый вид

        links.extend(tg_links_from_message)

        if message.forward is not None:
            if message.forward.chat_id is not None:
                if message.forward.chat.username is not None:
                    links.append(message.forward.chat_id)

        return links


    async def investigate(self, link: Union[str, int], last_messages: int=1000, check_links=True) -> Union[tuple[list[MessageForDatabase], Union[ChannelForDatabase, None], list[str]], tuple[list[MessageForDatabase], Union[ChannelForDatabase, None]]]:
        messages_with_event = []
        if check_links:
            links = []

        message = None
        async for message in self.client.iter_messages(link, limit=last_messages):
            message_for_database = self.checkEvent(message)

            if check_links:
                links_from_message = self.checkLinks(message)
                links.extend(links_from_message)

            if message_for_database is not None:
                messages_with_event.append(message_for_database)

        if message is None: # нет ни одного сообщения - ну и нахуй он нужен такой лол
            if check_links:
                return [], None, []
            else:
                return [], None

        if message.chat.username:
            chat_username = message.chat.username.replace("@", "t.me/")
        else:
            chat_username = message.chat.usernames[0].username.replace("@", "t.me/")
        channel = ChannelForDatabase(message.chat.id, message.chat.title, chat_username)

        if channel.id in self.subscribed:
            await self.client(telethon.tl.functions.channels.JoinChannelRequest(link))

        if check_links:
            return messages_with_event, channel, links
        else:
            return messages_with_event, channel


    async def grabChannelIdAndTitle(self, link: Union[str, int]) -> tuple[Union[int, None], Union[str, None]]:
        try:
            entity = await self.client.get_entity(link) # и мне не стыдно
            id = entity.id
            title = entity.title
        except Exception as e:
            logging.error(f"Failed to client.get_peer_id in grabChannelId: {e}")
            id = None
            title = None

        return id, title


