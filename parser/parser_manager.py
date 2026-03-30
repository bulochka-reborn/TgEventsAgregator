import asyncio
import logging
from typing import Union, Awaitable, Any

import redis
import os
import psycopg2
from telethon import events
import telethon

from parser import Parser, ChannelForDatabase


class RedisQuery:
    def __init__(self, channel_id: int, channel_link: str, message_id: str, action: str):
        self.channel_id = channel_id
        self.channel_link = channel_link
        self.message_id = message_id
        self.action = action

class ParserManager:
    def __init__(self, id: int,  parser: Parser, redis_client: redis.Redis, group_name: str, stream_name: str, last_messages: int, db_conn: psycopg2.extensions.connection):
        self.id = id

        self.parser = parser

        self.redis_client = redis_client
        self.group_name = group_name
        self.stream_name = stream_name

        self.db_conn = db_conn
        self.last_messages = last_messages
        self.parser.client.add_event_handler(self.handleNewMessage, events.NewMessage(incoming=True))


    async def setupStream(self):
        try:
            await self.redis_client.xgroup_create(self.stream_name, self.group_name, "$", True)
        except:
            pass # Ошибки busy group нет, хотя должна быть

    async def mainLoop(self):
        print("mainLoop")
        while True:
            redisQuery = await self.getRedisMessage()

            if not redisQuery:
                continue

            if redisQuery.channel_link:
                target = redisQuery.channel_link
            elif redisQuery.channel_id:
                target = redisQuery.channel_id
            else:
                logging.warning("Empty response was recieved in mainLoop")
                hollow_response = ChannelForDatabase()
                await self.addRedisResponse(redisQuery.message_id, hollow_response)
                await self.redis_client.xack(self.stream_name, self.group_name, redisQuery.message_id)
                continue

            if redisQuery.action == "grabIdAndTitle":
                channel_id, channel_title = await self.parser.grabChannelIdAndTitle(target)

                channel_data = ChannelForDatabase(channel_id, channel_title, )

                await self.addRedisResponse(redisQuery.message_id, channel_data)
            elif redisQuery.action == "parse":
                await self.parse(target, recursive=True)

            await self.redis_client.xack(self.stream_name, self.group_name, redisQuery.message_id)


    async def parse(self, target: Union[int, str], recursive: bool):
        if recursive:
            messages, links = await self.parser.investigate(target, check_links=True)
            if not links and not messages:
                return
        else:
            messages, channel = await self.parser.investigate(target, check_links=False)
            if not channel:
                return

        if not recursive:
            messages_unpacked = [(m.id, m.chat_id, m.text, m.imageLinks, m.expiration_date, m.event_type, m.date, m.time) for m in messages]

            with self.db_conn.cursor() as cursor:
                if messages_unpacked:
                    cursor.executemany(
                        "INSERT INTO posts (id, channel_id, text, images_link, expiration_date, event_type, date, time) VALUES (%s, %s, %s, %s, %s, %s, %s, %s) ON CONFLICT (id) DO NOTHING",
                        messages_unpacked)

            try:
                self.db_conn.commit()
            except Exception as e:
                logging.error(f"Failed to commit in recusrsiveParse: {e}")

            return

        all_messages = list(messages)
        all_channels = []

        if links:
            for link in links:
                extra_messages, extra_channel, _ = await self.parser.investigate(link, check_links=False)

                if extra_channel:
                    all_channels.append(extra_channel)

                if extra_messages:
                    all_messages.extend(extra_messages)

        messages_unpacked = [(m.id, m.chat_id, m.text, m.imageLinks, m.expiration_date, m.event_type, m.date, m.time)
                             for m in all_messages]

        channels_unpacked = [(self.id, c.id) for c in all_channels]

        if messages_unpacked or channels_unpacked:
            with self.db_conn.cursor() as cursor:
                if channels_unpacked:
                    cursor.executemany(
                        "INSERT INTO workers_parsers_subscriptions (worker_id, channel_id) VALUES (%s, %s) ON CONFLICT (worker_id, channel_id) DO NOTHING",
                        channels_unpacked)

                if messages_unpacked:
                    cursor.executemany(
                        "INSERT INTO posts (id, channel_id, text, images_link, expiration_date, event_type, date, time) VALUES (%s, %s, %s, %s, %s, %s, %s, %s) ON CONFLICT (id) DO NOTHING",
                        messages_unpacked)

            try:
                self.db_conn.commit()
            except Exception as e:
                logging.error(f"Failed to commit in recusrsiveParse: {e}")


    async def handleNewMessage(self, event: telethon.events.newmessage.NewMessage.Event):
        if not event.is_channel:
            return

        with self.db_conn.cursor() as cursor:
            cursor.execute("SELECT users_primary FROM channels WHERE id = %s", (event.chat_id,)) #TODO: добавить кеширование
            is_primary = cursor.fetchone()[0]

            if is_primary is None:
                return

            if is_primary[0]:
                await self.parse(event.chat_id, recursive=True)

            else:
                await self.parse(event.chat_id, recursive=False)


    async def getRedisMessage(self) -> Union[RedisQuery, None]:
        try:
            abandoned_task_response = await self.redis_client.xpending_range(self.stream_name, self.group_name, "-", "+", 1,"abandoned")

            if abandoned_task_response:
                response = await self.redis_client.xclaim(self.stream_name, self.group_name, "abandoned", 1000 * 5, abandoned_task_response[0])
                return response
        except Exception as e:
            logging.error(f"Failed to get abandoned job in getRedisMessage: {e}")

        try:
            response = await self.redis_client.xreadgroup(self.group_name, str(self.id), {self.stream_name: ">"}, count=1, block=1000)
        except Exception as e:
            logging.error(f"Failed to get job in getRedisMessage: {e}")
            return None

        if response:
            message_id, content = response[0][1][0]
            print(message_id, content)
            query = RedisQuery(int(content["channelId"]), content["channelLink"], message_id, content["action"])

            return query
        else:
            return None


    async def addRedisResponse(self, message_id: str, channel_for_database: ChannelForDatabase):
        try:
            await self.redis_client.rpush(message_id, channel_for_database.id)
            await self.redis_client.rpush(message_id, channel_for_database.name)
        except Exception as e:
            logging.error(f"Failed to rpush in addRedisResponse: {e}")
