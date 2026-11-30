USE `logicdb`;

-- 用户档案表：账号维度持久化（昵称/头像/道具快照），登录建号产物与快照来源
CREATE TABLE IF NOT EXISTS `user_profile` (
    `id`            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    `user_id`       VARCHAR(64)     NOT NULL COMMENT '账号ID（LoginReq.userId）',
    `nickname`      VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '昵称（v1 占位 = 账号）',
    `cur_avatar_id` INT             NOT NULL DEFAULT 0 COMMENT '当前头像ID（v1 未接头像系统 = 0）',
    `items`         JSON            NULL COMMENT '道具快照 JSON（map<itemId,count>，v1 为空）',
    `created_at`    DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
    `updated_at`    DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (`id`),
    UNIQUE KEY `uk_user_id` (`user_id`)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci COMMENT ='用户档案：登录建号持久化（MySQL 主存，Redis 缓存加速）';
