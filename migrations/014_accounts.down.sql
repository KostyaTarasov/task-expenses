UPDATE expenses SET category = 'прочее и непредвиденное' WHERE category = 'комиссии переводов';
ALTER TABLE expenses DROP CONSTRAINT expenses_category_check;
ALTER TABLE expenses ADD CONSTRAINT expenses_category_check CHECK (category IN (
  'продукты','транспорт','фастфуд и перекусы','кафе и рестораны','здоровье и аптека','личное','развлечения',
  'сигареты','красота и уход','связь и интернет','подарки','одежда и обувь','прочее и непредвиденное',
  'жильё и ЖКХ','покупки и хотелки','налоги','техника','путешествия','автомобиль',
  'бизнес: закупка','бизнес: реклама и услуги'
));

ALTER TABLE expenses DROP COLUMN transfer_id, DROP COLUMN account_amount, DROP COLUMN account_id;
ALTER TABLE incomes DROP COLUMN transfer_id, DROP COLUMN account_amount, DROP COLUMN account_id;
DROP TABLE transfers;
DROP TABLE accounts;
