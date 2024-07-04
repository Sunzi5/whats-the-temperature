use std::env;
extern crate dotenv;
use dotenv::dotenv;

use crate::models::data_frame::DataFrame;
use anyhow::Result;
use mongodb::{results::InsertOneResult, Client, Collection};

pub struct DataRepository {
    col: Collection<DataFrame>,
}

impl DataRepository {
    pub async fn init() -> Self {
        dotenv().ok();
        let uri = match env::var("MONGO_URI") {
            Ok(v) => v.to_string(),
            Err(_) => panic!("Error loading env variable: 'MONGO_URI'"),
        };
        let database = match env::var("MONGO_DATABASE") {
            Ok(v) => v.to_string(),
            Err(_) => panic!("Error loading database env variable 'MONGO_DATABASE'"),
        };
        let client = Client::with_uri_str(uri)
            .await
            .expect("Error connecting to MongoDB");
        let db = client.database(&database);
        let col: Collection<DataFrame> = db.collection("DataReadings");
        Self { col }
    }

    pub async fn insert_one(&self, new_sample: DataFrame) -> Result<InsertOneResult> {
        if new_sample.id.is_some() {
            todo!("Implement error handling for id")
        }

        if new_sample.device_id.is_empty() {
            todo!("Implement error handling for device_id")
        }

        let user = self.col.insert_one(new_sample, None).await?;
        Ok(user)
    }
}
