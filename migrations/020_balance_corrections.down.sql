UPDATE expenses SET category = 'прочее и непредвиденное' WHERE category = 'корректировка остатка';
UPDATE incomes SET category = 'прочее' WHERE category = 'корректировка остатка';
ALTER TABLE expenses DROP CONSTRAINT expenses_category_check;
ALTER TABLE expenses ADD CONSTRAINT expenses_category_check CHECK (category IN (
  'продукты','транспорт','фастфуд и перекусы','кафе и рестораны','здоровье и аптека','личное','развлечения',
  'сигареты','красота и уход','связь и интернет','подарки','одежда и обувь','прочее и непредвиденное',
  'жильё и ЖКХ','покупки и хотелки','налоги','техника','путешествия','автомобиль',
  'бизнес: закупка','бизнес: реклама и услуги','комиссии переводов','кредиты'
));

ALTER TABLE incomes DROP CONSTRAINT incomes_category_check;
ALTER TABLE incomes ADD CONSTRAINT incomes_category_check CHECK (category IN (
  'зарплата и премии','подработка','доход от бизнеса','продажа вещей','подарки и помощь',
  'кэшбэк и возвраты','доход от инвестиций','проценты по вкладам','прочее'
));
